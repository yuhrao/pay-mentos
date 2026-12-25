package mtls

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/grpcreflect/v2"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

func TestAuthorize(t *testing.T) {
	t.Parallel()

	const (
		walletService = "wallet.v1.WalletService"
		holdService   = "wallet.v1.HoldService"
	)
	nextCalled := false
	next := func(context.Context, connect.Spec, connect.ServerStream) error {
		nextCalled = true
		return nil
	}
	authorize := Authorize(map[string][]string{
		walletService: {"gateway"},
		holdService:   {"transfer"},
	})(next)

	tests := []struct {
		name    string
		peer    string
		service string
		allow   bool
	}{
		{"gateway wallet", "gateway", walletService, true},
		{"transfer wallet", "transfer", walletService, false},
		{"transfer hold", "transfer", holdService, true},
		{"gateway hold", "gateway", holdService, false},
		{"anonymous wallet", "", walletService, false},
		{"unknown service", "gateway", "wallet.v1.Unknown", false},
		{"verified reflection", "ops", grpcreflect.ReflectV1ServiceName, true},
		{"anonymous reflection", "", grpcreflect.ReflectV1ServiceName, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nextCalled = false
			ctx := withPeer(t.Context(), tt.peer)
			spec := connect.Spec{Procedure: "/" + tt.service + "/Call"}
			err := authorize(ctx, spec, nil)
			if tt.allow && err != nil {
				t.Fatalf("authorize = %v", err)
			}
			if !tt.allow && !errors.Is(err, apperr.ErrForbidden) {
				t.Fatalf("authorize = %v, want forbidden", err)
			}
			if nextCalled != tt.allow {
				t.Errorf("next called = %v, want %v", nextCalled, tt.allow)
			}
		})
	}
}

func TestIdentifyWithoutTLS(t *testing.T) {
	t.Parallel()

	got := "not called"
	handler := Identify(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = PeerFrom(r.Context())
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if got != "" {
		t.Errorf("peer = %q, want empty", got)
	}
}
