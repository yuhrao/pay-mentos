// Package grpcx runs our gRPC servers the same way everywhere: // interceptors, health checks and graceful shutdown.

package grpcx

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"

	"github.com/yuhrao/paymentos/internal/platform/authn"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	grpchealth "google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

type ServerOption func(s *Server)

func WithReflection() ServerOption {
	return func(s *Server) {
		s.withReflection = true
	}
}

// WithPublicServices marks services tokens are skipped for: machines call
// them, and their requests name the user they act for.
func WithPublicServices(names ...string) ServerOption {
	return func(s *Server) {
		s.public = append(s.public, names...)
	}
}

type Server struct {
	addr           string
	logger         *slog.Logger
	healthServer   *grpchealth.Server
	server         *grpc.Server
	public         []string // services that skip access tokens: machines call them
	withReflection bool
}

func NewServer(addr string, logger *slog.Logger, verifier *authn.Verifier, options ...ServerOption) *Server {
	s := &Server{
		addr:         addr,
		logger:       logger,
		healthServer: grpchealth.NewServer(),
		public:       []string{healthpb.Health_ServiceDesc.ServiceName},
	}
	// Options first: they may add public services, and need the server below.
	for _, opt := range options {
		opt(s)
	}
	s.server = grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(
			RequestID, Log(logger), Recover(logger), Errors, verifier.UnaryInterceptor(s.public...),
		),
	)
	healthpb.RegisterHealthServer(s.server, s.healthServer)
	if s.withReflection {
		reflection.Register(s.server)
	}
	return s
}

func (s *Server) RegisterServerService(registerFn func(grpcSrv *grpc.Server)) {
	registerFn(s.server)
}

// Serve serves on a caller-provided listener, so tests can dial the server
// directly, e.g. over a bufconn listener.
func (s *Server) Serve(lis net.Listener) {
	go func() {
		if err := s.server.Serve(lis); err != nil {
			s.logger.Error("grpc server failed", "err", err)
		}
	}()
}

func (s *Server) Start() {
	lis, err := net.Listen("tcp", s.addr)
	if err != nil {
		s.logger.Error("grpc listen", "err", err)
		os.Exit(1)
	}
	go func() {
		s.logger.Info("grpc server listening", "addr", lis.Addr().String())
		if err := s.server.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			s.logger.Error("grpc server failed", "err", err)
			os.Exit(1)
		}
	}()
}

func (s *Server) Stop(ctx context.Context) {
	s.healthServer.Shutdown()

	done := make(chan struct{})
	go func() {
		s.server.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		s.server.Stop()
	}
}
