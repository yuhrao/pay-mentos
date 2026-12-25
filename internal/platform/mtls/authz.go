package mtls

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/grpcreflect/v2"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/logging"
)

// Peer returns the name of the service at the other end of a connection: the
// one name in the certificate it showed, which our CA vouched for. It's ""
// when there's no verified certificate.
func Peer(cs *tls.ConnectionState) string {
	if cs == nil || len(cs.VerifiedChains) == 0 || len(cs.VerifiedChains[0][0].DNSNames) != 1 {
		return ""
	}

	return cs.VerifiedChains[0][0].DNSNames[0]
}

type peerKey struct{}

func withPeer(ctx context.Context, name string) context.Context {
	ctx = context.WithValue(ctx, peerKey{}, name)
	return logging.With(ctx, slog.String("peer", "name"))
}

// PeerFrom returns the name of the service that made the request, as Identify,
// Allow, or Authorize stored it in ctx.
func PeerFrom(ctx context.Context) string {
	name, _ := ctx.Value(peerKey{}).(string)
	return name
}

// Identify records the verified mTLS peer in every request's context. Connect
// uses it for service authorization; an empty name remains unauthenticated.
func Identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withPeer(r.Context(), Peer(r.TLS))))
	})
}

// Allow is middleware that only lets the named services through. Any other
// caller gets a 403, even with a certificate from our CA, and so does a
// request that didn't come over mTLS at all.
func Allow(names ...string) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name := Peer(r.TLS)
			if !slices.Contains(names, name) {
				slog.WarnContext(r.Context(), "caller refused", "peer", name, "path", r.URL.Path)
				httpx.Error(w, r, fmt.Errorf("%w: %q may not call this", apperr.ErrForbidden, name))
				return
			}
			next.ServeHTTP(w, r.WithContext(withPeer(r.Context(), name)))
		})
	}
}

// Authorize allows only the listed certificate identities to call each Connect
// service. A service that isn't listed can't be called at all. Reflection is
// available to any verified peer; wallet only registers it in development.
func Authorize(callers map[string][]string) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			name := PeerFrom(ctx)
			service, _, _ := strings.Cut(strings.TrimPrefix(spec.Procedure, "/"), "/")
			reflection := service == grpcreflect.ReflectV1ServiceName || service == grpcreflect.ReflectV1AlphaServiceName
			if reflection && name != "" {
				return next(ctx, spec, stream)
			}
			if !slices.Contains(callers[service], name) {
				slog.WarnContext(ctx, "caller refused", "peer", name, "method", spec.Procedure)
				return fmt.Errorf("%w: %q may not call %s", apperr.ErrForbidden, name, service)
			}
			return next(ctx, spec, stream)
		}
	}
}
