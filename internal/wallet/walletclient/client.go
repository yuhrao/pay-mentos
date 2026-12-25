// Package walletclient calls the wallet's Connect API, with deadlines,
// retries and request IDs set up right in one place.
package walletclient

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	walletv1connect "github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"github.com/yuhrao/paymentos/internal/platform/connectx"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// The RPCs safe to repeat, and the errors worth repeating them on. Reads retry
// Unavailable; writes too retry Aborted, another request with the same
// idempotency key in flight.
var (
	_reads = map[string]struct{}{
		walletv1connect.WalletServiceCreateWalletProcedure: {},
		walletv1connect.WalletServiceGetWalletProcedure:    {},
		walletv1connect.WalletServiceGetBalanceProcedure:   {},
	}
	_writes = map[string]struct{}{
		walletv1connect.WalletServiceTransferProcedure: {},
		walletv1connect.WalletServiceDepositProcedure:  {},
		walletv1connect.HoldServiceHoldProcedure:       {},
		walletv1connect.HoldServiceCaptureProcedure:    {},
		walletv1connect.HoldServiceReleaseProcedure:    {},
	}
)

const (
	_maxAttempts     = 3
	_initialBackoff  = 200 * time.Millisecond
	_maxBackoff      = 2 * time.Second
	_backoffFactor   = 2
	_maxRetryTokens  = 10
	_retryTokenRatio = 0.1
)

// Client is a connection to the wallet service's Connect API: its wallet and
// hold services, over mTLS, closed with Close.
type Client struct {
	walletv1connect.WalletServiceClient
	walletv1connect.HoldServiceClient

	transport *http.Transport
	retries   *retryTokens
	stop      context.CancelFunc
	done      chan struct{}
}

// New connects to the wallet service at target, an https URL, with creds, and
// fails calls that take longer than the given timeout, retries included. The
// caller closes the client.
func New(target string, creds *tls.Config, timeout time.Duration) (*Client, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("wallet client: target must be an https URL, got %q", target)
	}
	transport := &http.Transport{
		TLSClientConfig:   creds,
		ForceAttemptHTTP2: true,
	}
	httpClient := &http.Client{Transport: otelhttp.NewTransport(transport)}
	retries := newRetryTokens()
	client := connect.NewClient(
		connecthttp.NewTransport(httpClient, target),
		connectx.PropagateRequestID,
		retries.interceptor(timeout),
	)
	ctx, cancel := context.WithCancel(context.Background())
	// Idle HTTP/2 connections are closed every so often, so they reconnect
	// and may reach a different replica: gRPC did this with MaxConnectionAge.
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				transport.CloseIdleConnections()
			}
		}
	}()
	return &Client{
		WalletServiceClient: walletv1connect.NewWalletServiceClient(client),
		HoldServiceClient:   walletv1connect.NewHoldServiceClient(client),
		transport:           transport,
		retries:             retries,
		stop:                cancel,
		done:                done,
	}, nil
}

func (c *Client) Close() error {
	c.stop()
	<-c.done
	c.transport.CloseIdleConnections()
	return nil
}
