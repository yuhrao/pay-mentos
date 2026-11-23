package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPServerProbes(t *testing.T) {
	const addr = "127.0.0.1:8082"
	srv := NewHTTPServer(addr, slog.New(slog.DiscardHandler),
		WithDefaultHealtzEndpoint(),
		WithReadyzEndpoint(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}),
	)
	if srv.server.Addr != addr {
		t.Errorf("address = %q, want %q", srv.server.Addr, addr)
	}

	for _, TC := range []struct {
		path   string
		status int
	}{
		{"/healthz", http.StatusOK},
		{"/readyz", http.StatusServiceUnavailable},
	} {
		rr := httptest.NewRecorder()
		srv.server.Handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, TC.path, nil))
		if rr.Code != TC.status {
			t.Errorf("GET %s = %d, want %d", TC.path, rr.Code, TC.status)
		}
	}
}

func TestHTTPServerLogsMiddlewareRejection(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	srv := NewHTTPServer(":0", logger, WithMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
	}))

	rr := httptest.NewRecorder()
	srv.server.Handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/private", nil))
	if rr.Code != http.StatusUnauthorized || rr.Header().Get(RequestIDHeader) == "" {
		t.Errorf("want 401 with a request ID, got %d with %v", rr.Code, rr.Header())
	}
	if !strings.Contains(logs.String(), "status=401") {
		t.Errorf("missing rejected request in access log: %s", &logs)
	}
}
