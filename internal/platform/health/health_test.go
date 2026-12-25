package health_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yuhrao/paymentos/internal/platform/health"
)

func TestProbe(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	if err := health.Probe(srv.Listener.Addr().String()); err != nil {
		t.Fatalf("Probe() = %v, want nil", err)
	}

	if err := health.Probe("not-an-addr"); err == nil {
		t.Error("Probe(not-an-addr) = nil, want error")
	}
}
