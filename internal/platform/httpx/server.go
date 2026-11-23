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
	mux         *http.ServeMux
	server      *http.Server
	middlewares []Middleware
	logger      *slog.Logger
}

func NewHTTPServer(addr string, logger *slog.Logger, options ...HTTPServerOption) *HTTPServer {
	srv := &HTTPServer{
		mux: http.NewServeMux(),
		server: &http.Server{
			Addr:              addr,
			ReadHeaderTimeout: 5 * time.Second,
			ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
		},
		middlewares: []Middleware{RequestID, AccessLog(logger), Recover(logger)},
		logger:      logger,
	}

	for _, optFn := range options {
		optFn(srv)
	}
	srv.mux.HandleFunc("/", NotFound)
	srv.server.Handler = Chain(srv.mux, srv.middlewares...)

	return srv
}

func (srv *HTTPServer) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	srv.mux.HandleFunc(pattern, handler)
}

func (srv *HTTPServer) Handle(pattern string, handler http.Handler) {
	srv.mux.Handle(pattern, handler)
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
