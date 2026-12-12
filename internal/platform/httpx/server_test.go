package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

func TestHTTPServerHandleError(t *testing.T) {
	srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler))
	srv.HandleError("GET /conflict", func(http.ResponseWriter, *http.Request) error {
		return apperr.ErrConflict
	})

	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/conflict", nil))

	if rr.Code != http.StatusConflict {
		t.Errorf("GET /conflict = %d, want %d", rr.Code, http.StatusConflict)
	}
	if !strings.Contains(rr.Body.String(), `"code":"conflict"`) {
		t.Errorf("body = %s, want conflict error", rr.Body.String())
	}
}

// The middlewares only count if the server goes through them wherever it's
// used as a handler, and if Observe learns the route that matched.
func TestHTTPServerObservesRoutes(t *testing.T) {
	srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler), WithMiddleware(Observe()))
	srv.HandleFunc("GET /observe/{id}", func(w http.ResponseWriter, r *http.Request) {})

	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/observe/42", nil))

	if rr.Header().Get(RequestIDHeader) == "" {
		t.Errorf("request went around the middlewares: no request ID in %v", rr.Header())
	}

	scrape := httptest.NewRecorder()
	promhttp.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(scrape.Body.String(), `route="/observe/{id}",`) {
		t.Errorf("no request counted on the route that matched:\n%s", scrape.Body.String())
	}
}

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
