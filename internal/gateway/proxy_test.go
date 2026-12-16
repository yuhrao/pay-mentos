package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"uuid"
)

func BenchmarkProxy(b *testing.B) {
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, fmt.Sprintf(`{"id": %q, "state": "pending"}`, uuid.NewV7()))
	}))

	b.Cleanup(svc.Close)
	target, _ := url.Parse(svc.URL)
	proxy := newProxy(target)
	for b.Loop() {
		proxy.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/transfers/42", nil))
	}
}
