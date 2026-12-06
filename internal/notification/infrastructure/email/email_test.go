package email_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/notification/infrastructure/config"
	"github.com/viethung213/gym-companion/internal/notification/infrastructure/email"
)

func TestFactory_Selection(t *testing.T) {
	tests := []struct {
		provider string
	}{
		{provider: "smtp"},
		{provider: "gmail"},
		{provider: "mock"},
		{provider: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			cfg := &config.Config{EmailProvider: tt.provider}
			p := email.NewEmailProvider(cfg)
			if p == nil {
				t.Fatal("expected non-nil provider from factory")
			}
		})
	}
}

func TestGmailProvider_DisabledFallbackDoesNotLogPII(t *testing.T) {
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})))
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})

	cfg := &config.Config{
		SMTPHost:     "smtp.gmail.com",
		SMTPPort:     "587",
		SMTPUsername: "",
		SMTPPassword: "",
	}

	provider := email.NewGmailProvider(cfg)
	secretOTP := "OTP-987654-SECRET"
	recipient := "alice.secret@example.com"
	subject := "Your Verification Code"

	err := provider.SendEmail(context.Background(), recipient, subject, "Your code is "+secretOTP)
	if err != nil {
		t.Fatalf("got error %v, want nil on disabled fallback", err)
	}

	logged := logBuf.String()
	if strings.Contains(logged, secretOTP) {
		t.Errorf("log leaked sensitive body/OTP: %s", logged)
	}
	if strings.Contains(logged, recipient) {
		t.Errorf("log leaked full recipient email PII: %s", logged)
	}
	if strings.Contains(logged, subject) {
		t.Errorf("log leaked email subject: %s", logged)
	}
	if !strings.Contains(logged, "a***@example.com") {
		t.Errorf("got log %q, want masked email a***@example.com", logged)
	}
}

func TestGmailProvider_EmptyRecipient(t *testing.T) {
	provider := email.NewGmailProvider(&config.Config{})
	err := provider.SendEmail(context.Background(), "", "Subject", "Body")
	if !errors.Is(err, email.ErrEmptyRecipient) {
		t.Fatalf("got error %v, want %v", err, email.ErrEmptyRecipient)
	}
}

func TestGmailProvider_MissingHostOrPort(t *testing.T) {
	tests := []struct {
		name string
		host string
		port string
	}{
		{name: "missing host", host: "", port: "465"},
		{name: "missing port", host: "mail.chien204.id.vn", port: ""},
		{name: "missing both", host: "", port: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{
				SMTPHost:        tt.host,
				SMTPPort:        tt.port,
				SMTPFromEmail:   "noreply@chien204.id.vn",
				SMTPDisableAuth: true,
			}
			provider := email.NewGmailProvider(cfg)
			err := provider.SendEmail(context.Background(), "user@example.com", "Subject", "Body")
			if !errors.Is(err, email.ErrMissingSMTPConfig) {
				t.Fatalf("got error %v, want %v", err, email.ErrMissingSMTPConfig)
			}
		})
	}
}

func TestGmailProvider_HeaderInjectionRejected(t *testing.T) {
	tests := []struct {
		name     string
		fromName string
		to       string
		subject  string
		wantErr  error
	}{
		{
			name:    "crlf in subject",
			to:      "user@example.com",
			subject: "Hello\r\nBcc: attacker@evil.com",
			wantErr: email.ErrInvalidHeaderValue,
		},
		{
			name:    "lf in subject",
			to:      "user@example.com",
			subject: "Hello\nX-Injected: yes",
			wantErr: email.ErrInvalidHeaderValue,
		},
		{
			name:    "nul in subject",
			to:      "user@example.com",
			subject: "Hello\x00World",
			wantErr: email.ErrInvalidHeaderValue,
		},
		{
			name:    "crlf in recipient",
			to:      "user@example.com\r\nBcc: evil@example.com",
			subject: "Normal Subject",
			wantErr: email.ErrInvalidHeaderValue,
		},
		{
			name:     "crlf in from name",
			fromName: "Gym\r\nBcc: evil@example.com",
			to:       "user@example.com",
			subject:  "Normal Subject",
			wantErr:  email.ErrInvalidHeaderValue,
		},
		{
			name:    "invalid email syntax",
			to:      "not-an-email",
			subject: "Normal Subject",
			wantErr: email.ErrInvalidEmailAddress,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{
				SMTPFromEmail:   "noreply@example.com",
				SMTPFromName:    tt.fromName,
				SMTPDisableAuth: true,
			}
			provider := email.NewGmailProvider(cfg)
			err := provider.SendEmail(context.Background(), tt.to, tt.subject, "Safe body")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("got error %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestGmailProvider_TimeoutOnStalledServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer func() { _ = ln.Close() }()

	// Accept connection and never send SMTP banner to simulate a stalled server.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		time.Sleep(2 * time.Second)
	}()

	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}

	cfg := &config.Config{
		SMTPHost:        host,
		SMTPPort:        port,
		SMTPFromEmail:   "noreply@example.com",
		SMTPDisableAuth: true,
		SMTPTimeout:     200 * time.Millisecond,
	}
	provider := email.NewGmailProvider(cfg)

	start := time.Now()
	err = provider.SendEmail(context.Background(), "user@example.com", "Timeout Test", "Body")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("got nil error, want timeout error on stalled SMTP server")
	}
	if elapsed > 1*time.Second {
		t.Errorf("got elapsed %v, want prompt timeout (< 1s)", elapsed)
	}
	_ = ln.Close()
	wg.Wait()
}

func TestGmailProvider_SendWithoutAuth_MailpitMode(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer func() { _ = ln.Close() }()

	var (
		mu       sync.Mutex
		received strings.Builder
		wg       sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		reader := bufio.NewReader(conn)
		writeLine := func(s string) {
			_, _ = conn.Write([]byte(s + "\r\n"))
		}

		writeLine("220 mailpit.local ESMTP")
		inData := false
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					writeLine("250 OK queued")
					continue
				}
				mu.Lock()
				received.WriteString(line)
				mu.Unlock()
				continue
			}

			upper := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				writeLine("250-mailpit.local")
				writeLine("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "RCPT TO:"):
				writeLine("250 OK")
			case upper == "DATA":
				inData = true
				writeLine("354 Start mail input")
			case upper == "QUIT":
				writeLine("221 Bye")
				return
			default:
				writeLine("250 OK")
			}
		}
	}()

	host, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}

	cfg := &config.Config{
		SMTPHost:        host,
		SMTPPort:        port,
		SMTPFromEmail:   "noreply@gymcompanion.vn",
		SMTPFromName:    "Gym Companion",
		SMTPDisableAuth: true,
		SMTPTimeout:     3 * time.Second,
	}
	provider := email.NewGmailProvider(cfg)

	err = provider.SendEmail(context.Background(), "khachhang@example.com", "Chào mừng", "Xin chào!")
	if err != nil {
		t.Fatalf("got error %v, want nil", err)
	}

	wg.Wait()
	mu.Lock()
	rawMsg := received.String()
	mu.Unlock()

	if !strings.Contains(rawMsg, "From: \"Gym Companion\" <noreply@gymcompanion.vn>") {
		t.Errorf("got raw message %q, want properly formatted From header", rawMsg)
	}
	if !strings.Contains(rawMsg, "To: khachhang@example.com") {
		t.Errorf("got raw message %q, want To header", rawMsg)
	}
	if !strings.Contains(rawMsg, "Xin chào!") {
		t.Errorf("got raw message %q, want body content", rawMsg)
	}
}

func TestMockEmailProvider(t *testing.T) {
	mock := email.NewMockEmailProvider()
	ctx := context.Background()

	err := mock.SendEmail(ctx, "user@example.com", "Hello", "World")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	sent := mock.GetSentEmails()
	if len(sent) != 1 {
		t.Fatalf("expected 1 sent email, got %d", len(sent))
	}
	if sent[0].To != "user@example.com" || sent[0].Subject != "Hello" || sent[0].Body != "World" {
		t.Errorf("sent email content mismatch: %+v", sent[0])
	}

	testErr := errors.New("smtp connection failed")
	mock.SetError(testErr)
	if err := mock.SendEmail(ctx, "user2@example.com", "Hi", "There"); !errors.Is(err, testErr) {
		t.Fatalf("expected error %v, got %v", testErr, err)
	}

	mock.Clear()
	if len(mock.GetSentEmails()) != 0 {
		t.Errorf("expected 0 emails after Clear")
	}
}
