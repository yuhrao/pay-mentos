package mtls_test

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/mtls"
	"github.com/yuhrao/paymentos/internal/platform/mtls/devca"
)

// issue makes a new CA, and credentials from it for each name.
func issue(t *testing.T, names ...string) map[string]*mtls.Config {
	t.Helper()
	ca, err := devca.New(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir, creds := t.TempDir(), map[string]*mtls.Config{}
	for _, name := range names {
		if err := ca.Write(dir, name); err != nil {
			t.Fatal(err)
		}
		if creds[name], err = mtls.Load(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return creds
}

// TestIdentify carries the verified certificate identity into Connect's handler.
func TestIdentify(t *testing.T) {
	t.Parallel()

	creds := issue(t, "wallet", "gateway")
	srv := httptest.NewUnstartedServer(mtls.Identify(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, mtls.PeerFrom(r.Context())) })))
	srv.TLS = creds["wallet"].Server()
	srv.StartTLS()
	t.Cleanup(srv.Close)

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: creds["gateway"].Client("wallet")}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "gateway" {
		t.Errorf("peer = %q, want gateway", body)
	}
}

// TestAllow calls an internal API that only ops may call, as the transfer
// service's review API is.
func TestAllow(t *testing.T) {
	t.Parallel()
	creds := issue(t, "transfer", "gateway", "ops")
	srv := httptest.NewUnstartedServer(mtls.Allow("ops")(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, mtls.PeerFrom(r.Context())) })))
	srv.TLS = creds["transfer"].Server()
	srv.StartTLS()
	t.Cleanup(srv.Close)

	client := func(name string) *tls.Config { return creds[name].Client("transfer") }
	anonymous := client("ops")
	anonymous.Certificates = nil
	forged := issue(t, "ops")["ops"].Client("transfer") // the right name, from someone else's CA
	forged.RootCAs = anonymous.RootCAs
	tests := []struct {
		name   string
		config *tls.Config
		want   string // the status and body, or the error
	}{
		{"no certificate", anonymous, "certificate required"},
		{"another CA", forged, "unknown certificate authority"},
		{"another service", client("gateway"), "403"},
		{"ops", client("ops"), "200 ops"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := &http.Client{Transport: &http.Transport{TLSClientConfig: tt.config}}
			resp, err := c.Get(srv.URL)
			got := fmt.Sprint(err)
			if err == nil {
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				got = fmt.Sprintf("%d %s", resp.StatusCode, body)
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// TestServerNegotiatesHTTP2 serves the way wallet's internal port does, a
// TLS listener under a plain net/http server, and checks the two ends settle
// on HTTP/2: what gRPC clients need to call our RPCs.
func TestServerNegotiatesHTTP2(t *testing.T) {
	t.Parallel()

	creds := issue(t, "wallet", "gateway")
	srv := &http.Server{Handler: http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Proto) })}
	lis, err := tls.Listen("tcp", "127.0.0.1:0", creds["wallet"].Server())
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() { _ = srv.Close() })

	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig:   creds["gateway"].Client("wallet"),
		ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return net.Dial("tcp", lis.Addr().String())
		},
	}}
	resp, err := client.Get("https://wallet:" + lis.Addr().String()[len("127.0.0.1:"):])
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Proto != "HTTP/2.0" || resp.TLS.NegotiatedProtocol != "h2" {
		t.Errorf("negotiated %s (ALPN %q), want HTTP/2.0 (h2)", resp.Proto, resp.TLS.NegotiatedProtocol)
	}
}
