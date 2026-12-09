package gateway_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/yuhrao/paymentos/internal/gateway"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestProxy(t *testing.T) {
	t.Parallel()

	// Spans that record, so the call upstream carries a trace context to test.
	prev, prevPropagator := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	provider := sdktrace.NewTracerProvider()
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		_ = provider.Shutdown(context.Background())
		otel.SetTracerProvider(prev)
		otel.SetTextMapPropagator(prevPropagator)
	})

	// A fake auth service, which answers with the headers it got.
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Got-Request-ID", r.Header.Get("X-Request-ID"))
		w.Header().Set("Got-Traceparent", r.Header.Get("Traceparent"))
		w.Header().Set("Got-Forwarded-For", r.Header.Get("X-Forwarded-For"))
	}))
	t.Cleanup(auth.Close)
	authURL, _ := url.Parse(auth.URL)
	gw := gateway.New(gateway.Config{
		AuthURL: authURL, Redis: testRedis(t), IPLimit: 10,
		UserLimit: 10, Logger: slog.New(slog.DiscardHandler),
	})

	req := httptest.NewRequest("POST", "/v1/auth/login", nil)
	req.RemoteAddr = "203.0.113.7:51234"
	req.Header.Set("X-Request-ID", "req-42")
	req.Header.Set("X-Forwarded-For", "6.6.6.6") // made up by the client
	rr := httptest.NewRecorder()
	gw.ServeHTTP(rr, req)

	// Auth gets our request ID and the real address. The client gets one ID back.
	got := rr.Header()
	if got.Get("Got-Request-ID") != "req-42" || got.Get("Got-Forwarded-For") != "203.0.113.7" {
		t.Errorf("auth got request ID %q from %q, want req-42 from 203.0.113.7",
			got.Get("Got-Request-ID"), got.Get("Got-Forwarded-For"))
	}
	if ids := got.Values("X-Request-ID"); len(ids) != 1 {
		t.Errorf("X-Request-ID = %v, want exactly one", ids)
	}
	// The call upstream continues this request's trace.
	if !strings.HasPrefix(got.Get("Got-Traceparent"), "00-") {
		t.Errorf("auth got no trace context: %q", got.Get("Got-Traceparent"))
	}
}
