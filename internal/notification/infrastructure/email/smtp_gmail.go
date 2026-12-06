package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/viethung213/gym-companion/internal/notification/application/port"
	"github.com/viethung213/gym-companion/internal/notification/infrastructure/config"
)

const (
	implicitTLSPort    = "465"
	defaultSMTPTimeout = 15 * time.Second
)

var (
	// ErrEmptyRecipient indicates the recipient email address is empty.
	ErrEmptyRecipient = errors.New("recipient email cannot be empty")
	// ErrInvalidHeaderValue indicates a header field contains forbidden CR/LF/NUL characters.
	ErrInvalidHeaderValue = errors.New("email header contains forbidden control characters")
	// ErrInvalidEmailAddress indicates an email address failed RFC 5322 parsing.
	ErrInvalidEmailAddress = errors.New("invalid email address")
	// ErrMissingSMTPConfig indicates SMTP_HOST or SMTP_PORT is not configured.
	ErrMissingSMTPConfig = errors.New("smtp host and port are required")
)

var _ port.EmailProvider = (*GmailProvider)(nil)

type GmailProvider struct {
	host        string
	port        string
	username    string
	password    string
	fromEmail   string
	fromName    string
	disableAuth bool
	timeout     time.Duration
}

func NewGmailProvider(cfg *config.Config) *GmailProvider {
	if cfg == nil {
		return &GmailProvider{
			timeout: defaultSMTPTimeout,
		}
	}

	timeout := cfg.SMTPTimeout
	if timeout <= 0 {
		timeout = defaultSMTPTimeout
	}

	return &GmailProvider{
		host:        strings.TrimSpace(cfg.SMTPHost),
		port:        strings.TrimSpace(cfg.SMTPPort),
		username:    cfg.SMTPUsername,
		password:    cfg.SMTPPassword,
		fromEmail:   strings.TrimSpace(cfg.SMTPFromEmail),
		fromName:    strings.TrimSpace(cfg.SMTPFromName),
		disableAuth: cfg.SMTPDisableAuth,
		timeout:     timeout,
	}
}

func (p *GmailProvider) SendEmail(ctx context.Context, to, subject, body string) error {
	toAddr, err := sanitizeAndParseAddress(to)
	if err != nil {
		return err
	}
	if err = validateHeaderValue(subject); err != nil {
		return fmt.Errorf("subject: %w", err)
	}
	if err = validateHeaderValue(p.fromName); err != nil {
		return fmt.Errorf("from name: %w", err)
	}

	if !p.disableAuth && (p.username == "" || p.password == "") {
		slog.WarnContext(ctx, "SMTP disabled (dry run): missing credentials",
			slog.String("to_masked", maskEmail(toAddr)),
			slog.Int("body_len", len(body)),
		)
		return nil
	}

	if p.host == "" || p.port == "" {
		return ErrMissingSMTPConfig
	}

	fromAddr, err := p.resolveFromAddress()
	if err != nil {
		return fmt.Errorf("from email: %w", err)
	}

	msg := buildMessage(fromAddr, p.fromName, toAddr, subject, body)

	sendCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		sendCtx, cancel = context.WithTimeout(ctx, p.timeout)
		defer cancel()
	}

	if err = sendCtx.Err(); err != nil {
		return fmt.Errorf("context canceled before sending email: %w", err)
	}

	addr := net.JoinHostPort(p.host, p.port)
	if err = p.sendSMTP(sendCtx, addr, fromAddr, toAddr, msg); err != nil {
		return fmt.Errorf("send email via smtp (%s): %w", addr, err)
	}
	return nil
}

func (p *GmailProvider) sendSMTP(
	ctx context.Context,
	addr, fromAddr, toAddr string,
	msg []byte,
) error {
	dialer := &net.Dialer{Timeout: p.timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("dial smtp: %w", err)
	}

	stopCancel := context.AfterFunc(ctx, func() {
		_ = conn.Close()
	})
	defer stopCancel()

	if deadline, ok := ctx.Deadline(); ok {
		if err = conn.SetDeadline(deadline); err != nil {
			_ = conn.Close()
			return fmt.Errorf("set smtp deadline: %w", err)
		}
	}

	tlsCfg := &tls.Config{
		ServerName: p.host,
		MinVersion: tls.VersionTLS12,
	}

	useImplicitTLS := p.port == implicitTLSPort
	if useImplicitTLS {
		tlsConn := tls.Client(conn, tlsCfg)
		if err = tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return fmt.Errorf("smtp tls handshake: %w", err)
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, p.host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("create smtp client: %w", err)
	}
	defer func() {
		_ = client.Close()
	}()

	if !useImplicitTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err = client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		}
	}

	if !p.disableAuth {
		auth := smtp.PlainAuth("", p.username, p.password, p.host)
		if err = client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err = client.Mail(fromAddr); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err = client.Rcpt(toAddr); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}

	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data open: %w", err)
	}
	if _, err = writer.Write(msg); err != nil {
		_ = writer.Close()
		return fmt.Errorf("smtp data write: %w", err)
	}
	if err = writer.Close(); err != nil {
		return fmt.Errorf("smtp data close: %w", err)
	}

	if err = client.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

func (p *GmailProvider) resolveFromAddress() (string, error) {
	raw := p.fromEmail
	if raw == "" {
		raw = strings.TrimSpace(p.username)
	}
	if raw == "" {
		return "", fmt.Errorf("%w: sender email is empty", ErrInvalidEmailAddress)
	}
	return sanitizeAndParseAddress(raw)
}

func sanitizeAndParseAddress(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrEmptyRecipient
	}
	if err := validateHeaderValue(trimmed); err != nil {
		return "", err
	}
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil || parsed.Address == "" {
		return "", fmt.Errorf("%w: %s", ErrInvalidEmailAddress, maskEmail(trimmed))
	}
	return parsed.Address, nil
}

func validateHeaderValue(val string) error {
	if strings.ContainsAny(val, "\r\n\x00") {
		return ErrInvalidHeaderValue
	}
	return nil
}

func buildMessage(fromAddr, fromName, toAddr, subject, body string) []byte {
	fromHeader := (&mail.Address{Name: fromName, Address: fromAddr}).String()
	encodedSubject := mime.QEncoding.Encode("utf-8", subject)

	var b strings.Builder
	b.WriteString("From: ")
	b.WriteString(fromHeader)
	b.WriteString("\r\nTo: ")
	b.WriteString(toAddr)
	b.WriteString("\r\nSubject: ")
	b.WriteString(encodedSubject)
	b.WriteString("\r\nMIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n\r\n")
	b.WriteString(body)
	return []byte(b.String())
}

func maskEmail(addr string) string {
	at := strings.IndexByte(addr, '@')
	if at <= 0 {
		return "***"
	}
	local := addr[:at]
	domain := addr[at:]
	if len(local) <= 1 {
		return "*" + domain
	}
	return local[:1] + "***" + domain
}
