package grpcx

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/authn"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/test/bufconn"
)

func TestServerShutdownWithHealthWatcher(t *testing.T) {
	srv := NewServer(":0", slog.New(slog.DiscardHandler), authn.NewVerifier(nil))
	lis := bufconn.Listen(1024 * 1024)
	go func() { _ = srv.server.Serve(lis) }()
	t.Cleanup(srv.server.Stop)

	conn, err := grpc.NewClient("passthrough:///test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := healthpb.NewHealthClient(conn)
	req := &healthpb.HealthCheckRequest{}
	if resp, err := client.Check(ctx, req); err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("unauthenticated health check = %v, %v; want SERVING", resp, err)
	}
	watch, err := client.Watch(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := watch.Recv(); err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("initial health update = %v, %v; want SERVING", resp, err)
	}

	shutdownCtx, cancelShutdown := context.WithCancel(ctx)
	defer cancelShutdown()
	done := make(chan struct{})
	go func() {
		srv.Stop(shutdownCtx)
		close(done)
	}()
	if resp, err := watch.Recv(); err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_NOT_SERVING {
		t.Fatalf("shutdown health update = %v, %v; want NOT_SERVING", resp, err)
	}

	cancelShutdown()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("Stop did not return after shutdown was canceled")
	}
	if _, err := watch.Recv(); err == nil || ctx.Err() != nil {
		t.Fatalf("health watch error = %v, context error = %v; want the server to close the stream", err, ctx.Err())
	}
}
