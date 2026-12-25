// Package httpx is our HTTP toolkit: JSON responses, middleware, request
// IDs and errors mapped to status codes.
package httpx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// HTTPServerOption configures an HTTP server at construction: the options
// NewHTTPServer takes.
type HTTPServerOption func(srv *HTTPServer)

// WithDefaultHealtzEndpoint answers GET /healthz with a bare ok: a server
// that's up and listening.
func WithDefaultHealtzEndpoint() HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
			WriteJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
		})
	}
}

// WithHealtzEndpoint answers GET /healthz with the handler: a liveness probe
// custom to the service.
func WithHealtzEndpoint(handler func(w http.ResponseWriter, r *http.Request)) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.HandleFunc("GET /healthz", handler)
	}
}

// WithReadyzEndpoint answers GET /readyz with the handler: a readiness probe
// that checks what the service waits on, like its database.
func WithReadyzEndpoint(handler func(w http.ResponseWriter, r *http.Request)) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.HandleFunc("GET /readyz", handler)
	}
}

// WithMiddleware wraps every request, outermost first, in the middleware.
func WithMiddleware(middleware Middleware) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.middlewares = append(srv.middlewares, middleware)
	}
}

// WithObserveOptions passes options to the built-in Observe middleware,
// like otelhttp.WithPublicEndpointFn for an internet-facing server.
func WithObserveOptions(opts ...otelhttp.Option) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.observeOpts = opts
	}
}

// WithoutObservability drops the built-in Observe middleware, to add it
// later through WithMiddleware, with its own options.
func WithoutObservability() HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.observe = false
	}
}

// WithoutMetrics drops the default GET /metrics route, on a server whose
// port must not expose it, like the gateway's internet-facing one.
func WithoutMetrics() HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.metrics = false
	}
}

// WithTimeouts bounds each phase of a request: the whole request, responses,
// and idle keep-alive connections. ReadHeaderTimeout stays at 5 seconds.
func WithTimeouts(read, write, idle time.Duration) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.server.ReadTimeout = read
		srv.server.WriteTimeout = write
		srv.server.IdleTimeout = idle
	}
}

// HTTPServer is an HTTP server with the routes on its own ServeMux, run
// through the middlewares. Start serves them, Stop drains.
type HTTPServer struct {
	*http.ServeMux
	server      *http.Server
	middlewares []Middleware
	observe     bool
	observeOpts []otelhttp.Option
	metrics     bool
	probes      *Probes
	logger      *slog.Logger
}

// HandleError registers a handler that returns the error it wants written.
func (srv *HTTPServer) HandleError(pattern string, handler HandlerFunc) {
	srv.Handle(pattern, handler)
}

// NewHTTPServer returns an HTTP server on addr, configured by options. By
// default every request goes through Observe, RequestID, AccessLog and
// Recover, and the server serves GET /metrics. WithProbes adds the
// /healthz and /readyz routes; WithoutObservability and WithoutMetrics
// take the defaults off again.
func NewHTTPServer(addr string, logger *slog.Logger, options ...HTTPServerOption) *HTTPServer {
	srv := &HTTPServer{
		ServeMux: http.NewServeMux(),
		server: &http.Server{
			Addr:              addr,
			ReadHeaderTimeout: 5 * time.Second,
			ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
		},
		observe: true,
		metrics: true,
		logger:  logger,
		middlewares: []Middleware{
			RequestID,
			AccessLog(logger),
			Recover(logger),
		},
	}
	for _, optFn := range options {
		optFn(srv)
	}
	if srv.observe {
		srv.middlewares = append([]Middleware{Observe(srv.observeOpts...)}, srv.middlewares...)
	}
	if srv.metrics {
		srv.Handle("GET /metrics", promhttp.Handler())
	}
	srv.HandleFunc("/", NotFound)
	srv.server.Handler = Chain(Routes(srv.ServeMux), srv.middlewares...)

	return srv
}

// ServeHTTP runs the middlewares around the routes, wherever the server is used
// as a handler: on its own address, or inside another one like the gateway's.
func (srv *HTTPServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	srv.server.Handler.ServeHTTP(w, r)
}

// Start listens on the server's address and serves there until Stop. A
// listen failure is returned; a serve failure is only logged, since the
// listener is already up and the owner is the process that called Start.
func (srv *HTTPServer) Start() error {
	lis, err := net.Listen("tcp", srv.server.Addr)
	if err != nil {
		return fmt.Errorf("http listen %s: %w", srv.server.Addr, err)
	}

	go func() {
		srv.logger.Info("HTTP server listening", "addr", srv.server.Addr)
		if err := srv.server.Serve(lis); err != nil && !errors.Is(err, http.ErrServerClosed) {
			srv.logger.Error("server failed", "err", err)
		}
	}()

	return nil
}

func (srv *HTTPServer) Stop(ctx context.Context) {
	if err := srv.server.Shutdown(ctx); err != nil {
		srv.logger.Error("http shutdown failed", "err", err)
	}
}
