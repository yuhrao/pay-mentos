package authn

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
)

// Interceptor checks every RPC's token, except the services named public.
func (v *Verifier) Interceptor(public ...string) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			service, _, _ := strings.Cut(strings.TrimPrefix(spec.Procedure, "/"), "/")
			if slices.Contains(public, service) {
				return next(ctx, spec, stream)
			}

			info, ok := connect.CallInfoForServerContext(ctx)
			if !ok {
				return ErrMissingToken
			}
			values := info.RequestHeader().Values("authorization")
			if len(values) != 1 || bearer(values[0]) == "" {
				return ErrMissingToken
			}
			user, err := v.Verify(bearer(values[0]))
			if err != nil {
				slog.InfoContext(ctx, "access token refused", "err", err)
				return ErrInvalidToken
			}

			return next(withUser(ctx, user), spec, stream)
		}
	}
}

// WithToken returns a copy of ctx that sends token with every Connect call
// made with it: the client's half of Interceptor.
func WithToken(ctx context.Context, token string) context.Context {
	info, ok := connect.CallInfoForClientContext(ctx)
	if !ok {
		ctx, info = connect.NewClientContext(ctx)
	}
	info.RequestHeader().Set("Authorization", "Bearer "+token)
	return ctx
}
