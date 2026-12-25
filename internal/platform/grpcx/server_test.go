package grpcx

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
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

func TestMetricsRecordRPCs(t *testing.T) {
	newEnv := func(options ...ServerOption) *grpc.ClientConn {
		srv := NewServer(":0", slog.New(slog.DiscardHandler), authn.NewVerifier(nil), options...)
		lis := bufconn.Listen(1024 * 1024)
		srv.Serve(lis)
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
		return conn
	}

	count := func() uint64 {
		c, err := prometheus.DefaultGatherer.Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range c {
			if m.GetName() != "grpc_server_duration_seconds" {
				continue
			}
			for _, s := range m.GetMetric() {
				// The client library sorts labels by name: code, then method.
				if s.GetLabel()[0].GetValue() == "OK" &&
					s.GetLabel()[1].GetValue() == "/grpc.health.v1.Health/Check" {
					return s.GetHistogram().GetSampleCount()
				}
			}
		}
		return 0
	}

	before := count()
	if _, err := healthpb.NewHealthClient(newEnv()).Check(t.Context(), &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := count() - before; got != 1 {
		t.Fatalf("health check RPCs recorded = %v; want 1", got)
	}

	_, err := healthpb.NewHealthClient(newEnv(WithoutMetrics())).Check(t.Context(), &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := count() - before; got != 1 {
		t.Fatalf("RPCs recorded without metrics = %v; want only the first server's 1", got)
	}
}

func TestStartRefusesWithoutTransportCreds(t *testing.T) {
	srv := NewServer("127.0.0.1:0", slog.New(slog.DiscardHandler), authn.NewVerifier(nil))
	err := srv.Start()
	if err == nil || !strings.Contains(err.Error(), "no transport credentials") {
		t.Fatalf("Start without creds = %v; want a no-transport-credentials error", err)
	}

	srv = NewServer("127.0.0.1:0", slog.New(slog.DiscardHandler), authn.NewVerifier(nil),
		WithTransportCreds(insecure.NewCredentials()))
	if err := srv.Start(); err != nil {
		t.Fatalf("Start with creds = %v; want it listening", err)
	}
	t.Cleanup(srv.server.Stop)
}
