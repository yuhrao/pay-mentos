// Package gateway bridges browser requests to the services behind it: it // checks access tokens at the edge and forwards JSON.

package gateway

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/wallet/walletclient"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Config is what the gateway needs: services, token checks and limits.
type Config struct {
	AuthURL   *url.URL
	Wallet    *walletclient.Client
	WalletAPI *url.URL // the wallet's REST API, for the fx endpoints
	Transfers *url.URL // the transfer service, over HTTP
	Webhooks  *url.URL // the webhook service, over HTTP
	Verifier  *authn.Verifier
	Redis     *redis.Client
	IPLimit   int
	UserLimit int
	Origins   []string
	Logger    *slog.Logger
}

const (
	_authTimeout     = 5 * time.Second
	_walletTimeout   = 3 * time.Second
	_transferTimeout = 3 * time.Second
	_webhookTimeout  = 3 * time.Second
)

// New returns the gateway's handler.
func New(cfg Config) http.Handler {
	limiterByIP := NewLimiter(cfg.Redis, cfg.IPLimit, time.Minute).Middleware(clientIP)
	limiterByUser := NewLimiter(cfg.Redis, cfg.UserLimit, time.Minute).Middleware(userID)

	publicMiddleware := func(d time.Duration, h http.Handler) http.Handler {
		return httpx.Chain(h, limiterByIP, timeout(d))
	}

	privateMiddleware := func(d time.Duration, h http.Handler) http.Handler {
		return httpx.Chain(h, cfg.Verifier.Require, limiterByUser, timeout(d))
	}

	edge := otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return true })
	mux := httpx.NewHTTPServer("", cfg.Logger,
		// Starts new traces, whatever the client sends: we face the internet.
		httpx.WithObserveOptions(edge),
		// Metrics and probes belong on the ops port, not here.
		httpx.WithoutMetrics(),
		httpx.WithMiddleware(secureHeaders),
		httpx.WithMiddleware(cors(cfg.Origins)),
		httpx.WithMiddleware(limitBody(64<<10)),
	)

	auth := newProxy(cfg.AuthURL)
	mux.Handle("POST /v1/auth/register", publicMiddleware(_authTimeout, auth))
	mux.Handle("POST /v1/auth/login", publicMiddleware(_authTimeout, auth))
	mux.Handle("POST /v1/auth/refresh", publicMiddleware(_authTimeout, auth))
	mux.Handle("/v1/auth/", privateMiddleware(_authTimeout, auth))

	wallet := &walletAPI{client: cfg.Wallet}
	mux.Handle("POST /v1/wallets", privateMiddleware(_walletTimeout, rpc(wallet.create)))
	mux.Handle("GET /v1/wallets/{id}", privateMiddleware(_walletTimeout, rpc(wallet.get)))
	mux.Handle("GET /v1/wallets/{id}/balance", privateMiddleware(_walletTimeout, rpc(wallet.balance)))
	mux.Handle("POST /v1/wallets/{id}/deposits", privateMiddleware(_walletTimeout, rpc(wallet.deposit)))
	// Quotes and conversions: only our users call them, so they stay REST.
	mux.Handle("/v1/fx/", privateMiddleware(_walletTimeout, newProxy(cfg.WalletAPI)))
	// Transfers are sagas now: the transfer service runs them.
	transfers := newProxy(cfg.Transfers)
	mux.Handle("POST /v1/transfers", privateMiddleware(_transferTimeout, transfers))
	mux.Handle("GET /v1/transfers/{id}", privateMiddleware(_transferTimeout, transfers))

	// Webhook endpoints and their deliveries: the webhook service checks the rest.
	mux.Handle("/v1/webhooks/", privateMiddleware(_webhookTimeout, newProxy(cfg.Webhooks)))

	return mux
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubdomains")
		next.ServeHTTP(w, r)
	})
}

// timeout gives each request a deadline, which its context carries upstream.
func timeout(d time.Duration) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// limitBody caps request bodies at n bytes, the proxied ones too.
func limitBody(n int64) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, n)
			next.ServeHTTP(w, r)
		})
	}
}
