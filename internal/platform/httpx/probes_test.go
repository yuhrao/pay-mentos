package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// The metrics endpoint ships with the server, and counts what Observe saw.
func TestDefaultMetrics(t *testing.T) {
	srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler))
	srv.HandleFunc("GET /metrics-default/{id}", func(http.ResponseWriter, *http.Request) {})

	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics-default/9", nil))

	scrape := httptest.NewRecorder()
	promhttp.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(scrape.Body.String(), `route="/metrics-default/{id}",`) {
		t.Errorf("default Observe didn't count the request:\n%s", scrape.Body.String())
	}

	rr = httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rr.Code != http.StatusOK {
		t.Errorf("GET /metrics = %d, want 200", rr.Code)
	}
}

func TestWithoutMetrics(t *testing.T) {
	srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler), WithoutMetrics())

	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rr.Code != http.StatusNotFound {
		t.Errorf("GET /metrics = %d, want 404", rr.Code)
	}
}

func TestWithoutObservability(t *testing.T) {
	srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler), WithoutObservability())
	srv.HandleFunc("GET /unobserved/{id}", func(http.ResponseWriter, *http.Request) {})

	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/unobserved/1", nil))

	if rr.Header().Get(RequestIDHeader) == "" {
		t.Error("WithoutObservability must not take the other middlewares: no request ID")
	}

	scrape := httptest.NewRecorder()
	promhttp.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if strings.Contains(scrape.Body.String(), `route="/unobserved/{id}",`) {
		t.Errorf("request counted without Observe:\n%s", scrape.Body.String())
	}
}

func TestWithTimeouts(t *testing.T) {
	srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler),
		WithTimeouts(10*time.Second, 15*time.Second, 60*time.Second))

	if srv.server.ReadTimeout != 10*time.Second || srv.server.WriteTimeout != 15*time.Second || srv.server.IdleTimeout != 60*time.Second {
		t.Errorf("timeouts = %v/%v/%v, want 10s/15s/60s",
			srv.server.ReadTimeout, srv.server.WriteTimeout, srv.server.IdleTimeout)
	}
}

func TestWithDefaultTimeoutsIntact(t *testing.T) {
	srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler))
	if srv.server.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout = %v, want 5s", srv.server.ReadHeaderTimeout)
	}
}

func TestWithProbes(t *testing.T) {
	tests := []struct {
		name     string
		err      error // what the postgres check returns
		drain    bool
		ready    int // /readyz's status: /healthz must always be 200
		readyMsg string
	}{
		{"ready", nil, false, http.StatusOK, "ready"},
		{"database down", errors.New("connection refused"), false, http.StatusServiceUnavailable, "unavailable"},
		{"draining", nil, true, http.StatusServiceUnavailable, "draining"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := NewHTTPServer(":0", slog.New(slog.DiscardHandler), WithProbes(map[string]Check{
				"postgres": func(context.Context) error { return tt.err },
			}))
			if tt.drain {
				srv.Probes().Drain(0)
			}

			for path, want := range map[string]int{"/healthz": http.StatusOK, "/readyz": tt.ready} {
				rr := httptest.NewRecorder()
				srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
				if rr.Code != want {
					t.Errorf("%s: status %d, want %d", path, rr.Code, want)
				}
				if path == "/readyz" && !strings.Contains(rr.Body.String(), tt.readyMsg) {
					t.Errorf("readyz body = %s, want %s in it", rr.Body, tt.readyMsg)
				}
			}

			rr := httptest.NewRecorder()
			srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/healthz-after-draining", nil))
			if rr.Code != http.StatusNotFound {
				t.Errorf("GET unknown = %d, want 404", rr.Code)
			}
		})
	}
}

// A gateway-like setup: the public port keeps /metrics and probes off; the
// ops port serves both.
func TestOpsPortSeparation(t *testing.T) {
	public := NewHTTPServer(":0", slog.New(slog.DiscardHandler), WithoutMetrics())
	ops := NewHTTPServer(":0", slog.New(slog.DiscardHandler), WithProbes(map[string]Check{}))

	for _, tt := range []struct {
		name string
		srv  *HTTPServer
		path string
		want int
	}{
		{"public /metrics", public, "/metrics", http.StatusNotFound},
		{"public /healthz", public, "/healthz", http.StatusNotFound},
		{"public /readyz", public, "/readyz", http.StatusNotFound},
		{"ops /metrics", ops, "/metrics", http.StatusOK},
		{"ops /healthz", ops, "/healthz", http.StatusOK},
		{"ops /readyz", ops, "/readyz", http.StatusOK},
	} {
		rr := httptest.NewRecorder()
		tt.srv.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rr.Code != tt.want {
			t.Errorf("%s: status %d, want %d", tt.name, rr.Code, tt.want)
		}
	}
}
