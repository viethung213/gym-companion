package middleware

import (
	"context"

	"connectrpc.com/connect/v2"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

const (
	headerXLocale        = "X-Locale"
	headerAcceptLanguage = "Accept-Language"
)

// NewConnectLocaleInterceptor extracts the client's preferred locale from the
// incoming X-Locale or Accept-Language header and attaches it to the request
// context for downstream handlers and repositories.
func NewConnectLocaleInterceptor() connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			info, _ := connect.CallInfoForServerContext(ctx)
			if info != nil && info.RequestHeader() != nil {
				raw := info.RequestHeader().Get(headerXLocale)
				if raw == "" {
					raw = info.RequestHeader().Get(headerAcceptLanguage)
				}
				if raw != "" {
					ctx = i18n.WithLocale(ctx, i18n.Parse(raw))
				}
			}
			return next(ctx, spec, stream)
		}
	}
}
