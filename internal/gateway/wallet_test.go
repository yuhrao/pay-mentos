package gateway

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"github.com/yuhrao/paymentos/internal/wallet/walletclient"
)

// fakeWallet answers deposits like the wallet does: it records the token it
// was called with, and flags replays in a response header.
type fakeWallet struct {
	walletv1connect.UnimplementedWalletServiceHandler
	authorization string
}

func (f *fakeWallet) Deposit(ctx context.Context, req *walletv1.DepositRequest) (*walletv1.DepositResponse, error) {
	info, _ := connect.CallInfoForServerContext(ctx)
	f.authorization = info.RequestHeader().Get("Authorization")
	if req.GetIdempotencyKey() == "replay" {
		info.ResponseHeader().Set(idempotency.ReplayHeader, "true")
	}
	return &walletv1.DepositResponse{TransactionId: "tx", WalletId: req.GetWalletId(), Amount: req.GetAmount()}, nil
}

func TestWalletDepositForwardsTokenAndReplay(t *testing.T) {
	t.Parallel()

	fake := &fakeWallet{}
	rpc := connect.NewServer()
	walletv1connect.RegisterWalletServiceHandler(rpc, fake)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, rpc)
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	client, err := walletclient.New(srv.URL, &tls.Config{InsecureSkipVerify: true}, time.Second) //nolint:gosec
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	tests := []struct {
		name   string
		key    string
		replay string
	}{
		{"first run", "first", ""},
		{"replay", "replay", "true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/v1/wallets/w/deposits", strings.NewReader(`{"amount":1050,"currency":"USD"}`))
			r.SetPathValue("id", "w")
			r.Header.Set("Authorization", "Bearer token-1")
			r.Header.Set(idempotency.KeyHeader, tt.key)
			w := httptest.NewRecorder()

			api := &walletAPI{client: client}
			if err := api.deposit(w, r); err != nil {
				t.Fatalf("deposit: %v", err)
			}
			if fake.authorization != "Bearer token-1" {
				t.Errorf("wallet got authorization %q", fake.authorization)
			}
			if got := w.Header().Get(idempotency.ReplayHeader); got != tt.replay {
				t.Errorf("replay header = %q, want %q", got, tt.replay)
			}
			var body depositJSON
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.TransactionID != "tx" || body.Amount.Amount != 1050 {
				t.Errorf("body = %s (%v)", w.Body, err)
			}
		})
	}
}
