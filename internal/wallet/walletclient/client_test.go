package walletclient

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	walletv1connect "github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
)

// scripted answers each call with the next error in script, then succeeds:
// enough to count attempts and drive the retry policy.
type scripted struct {
	calls atomic.Int64
	after map[string]map[int]*connect.Error
}

func (s *scripted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := int(s.calls.Add(1))
	if err := s.after[r.URL.Path][n]; err != nil {
		_ = connecthttp.NewErrorWriter().Write(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/proto")
	_, _ = w.Write(nil) // an empty protobuf message
}

func newClient(t *testing.T, handler http.Handler, timeout time.Duration) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	client, err := New(srv.URL, &tls.Config{InsecureSkipVerify: true}, timeout) //nolint:gosec
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestClientRetries(t *testing.T) {
	t.Parallel()

	unavailable := func() *connect.Error { return connect.NewError(connect.CodeUnavailable, "down") }
	aborted := func() *connect.Error { return connect.NewError(connect.CodeAborted, "in flight") }
	type call func(*Client) error
	getBalance := func(c *Client) error {
		_, err := c.GetBalance(t.Context(), &walletv1.GetBalanceRequest{})
		return err
	}
	transfer := func(c *Client) error {
		_, err := c.Transfer(t.Context(), &walletv1.TransferRequest{})
		return err
	}
	deposit := func(c *Client) error {
		_, err := c.Deposit(t.Context(), &walletv1.DepositRequest{})
		return err
	}
	capture := func(c *Client) error {
		_, err := c.Capture(t.Context(), &walletv1.CaptureRequest{})
		return err
	}
	tests := []struct {
		name      string
		procedure string
		fails     []func() *connect.Error
		wantCalls int64
		wantCode  connect.Code // 0 means success
		call      call
	}{
		{
			"read retries Unavailable", walletv1connect.WalletServiceGetBalanceProcedure,
			[]func() *connect.Error{unavailable},
			2, 0, getBalance,
		},
		{
			"read retries Unavailable twice", walletv1connect.WalletServiceGetBalanceProcedure,
			[]func() *connect.Error{unavailable, unavailable},
			3, 0, getBalance,
		},
		{
			"write retries Aborted", walletv1connect.WalletServiceTransferProcedure,
			[]func() *connect.Error{aborted},
			2, 0, transfer,
		},
		{
			"write retries Unavailable", walletv1connect.WalletServiceDepositProcedure,
			[]func() *connect.Error{unavailable, unavailable},
			3, 0, deposit,
		},
		{
			"hold retries Aborted", walletv1connect.HoldServiceCaptureProcedure,
			[]func() *connect.Error{aborted},
			2, 0, capture,
		},
		{
			"terminal error", walletv1connect.WalletServiceGetBalanceProcedure,
			[]func() *connect.Error{func() *connect.Error { return connect.NewError(connect.CodeNotFound, "gone") }},
			1, connect.CodeNotFound, getBalance,
		},
		{
			"read does not retry Aborted", walletv1connect.WalletServiceGetBalanceProcedure,
			[]func() *connect.Error{aborted},
			1, connect.CodeAborted, getBalance,
		},
		{
			"exhausts attempts", walletv1connect.WalletServiceGetBalanceProcedure,
			[]func() *connect.Error{unavailable, unavailable, unavailable},
			3, connect.CodeUnavailable, getBalance,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handler := &scripted{after: map[string]map[int]*connect.Error{tt.procedure: {}}}
			for i, fail := range tt.fails {
				handler.after[tt.procedure][i+1] = fail()
			}
			client := newClient(t, handler, 5*time.Second)
			err := tt.call(client)
			if handler.calls.Load() != tt.wantCalls {
				t.Errorf("calls = %d, want %d", handler.calls.Load(), tt.wantCalls)
			}
			if tt.wantCode == 0 && err != nil {
				t.Errorf("error = %v, want success", err)
			}
			if tt.wantCode != 0 && connect.CodeOf(err) != tt.wantCode {
				t.Errorf("code = %s, want %s (%v)", connect.CodeOf(err), tt.wantCode, err)
			}
		})
	}
}

func TestClientDeadlineCoversRetries(t *testing.T) {
	t.Parallel()

	handler := &scripted{after: map[string]map[int]*connect.Error{
		walletv1connect.WalletServiceGetBalanceProcedure: {1: connect.NewError(connect.CodeUnavailable, "down")},
	}}
	client := newClient(t, handler, 20*time.Millisecond)
	start := time.Now()
	_, err := client.GetBalance(t.Context(), &walletv1.GetBalanceRequest{})
	if connect.CodeOf(err) != connect.CodeDeadlineExceeded {
		t.Fatalf("code = %v, want deadline exceeded (%v)", connect.CodeOf(err), err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("call took %s, want the timeout to bound retries", elapsed)
	}
}

func TestClientThrottle(t *testing.T) {
	t.Parallel()

	// alwaysDown fails every call while it is down, then succeeds.
	type alwaysDown struct {
		calls atomic.Int64
		down  atomic.Bool
	}
	handler := &alwaysDown{}
	handler.down.Store(true)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.calls.Add(1)
		w.Header().Set("Content-Type", "application/proto")
		if handler.down.Load() {
			_ = connecthttp.NewErrorWriter().Write(w, r, connect.NewError(connect.CodeUnavailable, "down"))
			return
		}
	}))
	t.Cleanup(server.Close)
	client, err := New(server.URL, &tls.Config{InsecureSkipVerify: true}, 5*time.Second) //nolint:gosec
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	// Every call spends two tokens on retries, so the bucket of ten runs dry.
	for range 5 {
		if _, err := client.GetBalance(t.Context(), &walletv1.GetBalanceRequest{}); connect.CodeOf(err) != connect.CodeUnavailable {
			t.Fatalf("code = %v, want unavailable", connect.CodeOf(err))
		}
	}
	before := handler.calls.Load()
	_, err = client.GetBalance(t.Context(), &walletv1.GetBalanceRequest{})
	if handler.calls.Load() != before+1 {
		t.Errorf("throttled attempts = %d, want 1", handler.calls.Load()-before)
	}
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("code = %v, want unavailable", connect.CodeOf(err))
	}

	// A success pays tokens back.
	client.retries.mu.Lock()
	spent := client.retries.tokens
	client.retries.mu.Unlock()
	handler.down.Store(false)
	if _, err := client.GetBalance(t.Context(), &walletv1.GetBalanceRequest{}); err != nil {
		t.Fatal(err)
	}
	client.retries.mu.Lock()
	paid := client.retries.tokens
	client.retries.mu.Unlock()
	if paid <= spent {
		t.Errorf("tokens = %v after a success, want more than %v", paid, spent)
	}
}

func TestClientSendsRequestID(t *testing.T) {
	t.Parallel()

	var got atomic.Value
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("X-Request-ID"))
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(nil)
	})
	client := newClient(t, handler, 5*time.Second)
	ctx, _ := httpx.WithRequestID(t.Context(), "req-42")
	_, err := client.GetBalance(ctx, &walletv1.GetBalanceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Load() != "req-42" {
		t.Errorf("request ID = %v, want req-42", got.Load())
	}
}

func TestNewRejectsBadTarget(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"", "http://wallet:9091", "wallet:9091"} {
		if _, err := New(target, nil, time.Second); err == nil {
			t.Errorf("New(%q) succeeded, want an error", target)
		}
	}
}
