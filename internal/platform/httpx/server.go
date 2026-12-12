// Package httpx is our HTTP toolkit: JSON responses, middleware, request
// IDs and errors mapped to status codes.

package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"
)

type HTTPServerOption func(srv *HTTPServer)

func WithDefaultHealtzEndpoint() HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
			WriteJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
		})
	}
}

func WithHealtzEndpoint(handler func(w http.ResponseWriter, r *http.Request)) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.HandleFunc("GET /healthz", handler)
	}
}

func WithReadyzEndpoint(handler func(w http.ResponseWriter, r *http.Request)) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.HandleFunc("GET /readyz", handler)
	}
}

func WithMiddleware(middleware Middleware) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.middlewares = append(srv.middlewares, middleware)
	}
}

type HTTPServer struct {
	*http.ServeMux
	server      *http.Server
	middlewares []Middleware
	logger      *slog.Logger
}

// HandleError registers a handler that returns the error it wants written.
func (srv *HTTPServer) HandleError(pattern string, handler HandlerFunc) {
	srv.Handle(pattern, handler)
}

func NewHTTPServer(addr string, logger *slog.Logger, options ...HTTPServerOption) *HTTPServer {
	srv := &HTTPServer{
		ServeMux: http.NewServeMux(),
		server: &http.Server{
			Addr:              addr,
			ReadHeaderTimeout: 5 * time.Second,
			ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
		},
		middlewares: []Middleware{
			RequestID,
			AccessLog(logger),
			Recover(logger),
		},
		logger: logger,
	}

	for _, optFn := range options {
		optFn(srv)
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

func (srv *HTTPServer) Start() {
	go func() {
		srv.logger.Info("HTTP server listening", "addr", srv.server.Addr)
		if err := srv.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			srv.logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()
}

func (srv *HTTPServer) Stop(ctx context.Context) {
	if err := srv.server.Shutdown(ctx); err != nil {
		srv.logger.Error("http shutdown failed", "err", err)
	}
}
