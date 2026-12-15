package mtls

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/logging"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
)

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

func PeerFrom(ctx context.Context) string {
	name, _ := ctx.Value(peerKey{}).(string)
	return name
}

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

func Authorize(callers map[string][]string) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (resp any, err error) {
		var name string
		if p, ok := peer.FromContext(ctx); ok {
			if t, ok := p.AuthInfo.(credentials.TLSInfo); ok {
				name = Peer(&t.State)
			}
		}
		service, _, _ := strings.Cut(strings.TrimPrefix(info.FullMethod, "/"), "/")
		if !slices.Contains(callers[service], name) {
			slog.WarnContext(ctx, "caller refused", "peer", name, "method", info.FullMethod)
			return nil, fmt.Errorf("%w: %q may not call %s", apperr.ErrForbidden, name, service)
		}
		return handler(withPeer(ctx, name), req)
	}
}
