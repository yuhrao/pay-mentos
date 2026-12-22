// Package walletclient calls the wallet's gRPC API, with deadlines, // retries and request IDs set up right in one place.

package walletclient

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/internal/platform/grpcx"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

//go:embed serviceConfig.json
var _serviceConfig string

// Client is a connection to the wallet service's gRPC API: its wallet and
// hold services, over mTLS, closed with Close.
type Client struct {
	walletv1.WalletServiceClient
	walletv1.HoldServiceClient
	conn *grpc.ClientConn
}

// New dials the wallet service at target with creds, and fails calls that
// take longer than the given timeout. The caller closes the client.
func New(
	target string,
	creds credentials.TransportCredentials,
	timout time.Duration,
	opts ...grpc.DialOption,
) (*Client, error) {
	opts = append([]grpc.DialOption{
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultServiceConfig(_serviceConfig),
		grpc.WithChainUnaryInterceptor(grpcx.PropagateRequestID, deadline(timout)),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	}, opts...)

	conn, err := grpc.NewClient(target, opts...)
	if err != nil {
		return nil, fmt.Errorf("wallet client: %w", err)
	}

	return &Client{
		conn:                conn,
		WalletServiceClient: walletv1.NewWalletServiceClient(conn),
		HoldServiceClient:   walletv1.NewHoldServiceClient(conn),
	}, nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func deadline(timeout time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any,
		cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
	) error {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}
