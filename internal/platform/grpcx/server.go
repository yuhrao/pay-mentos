package grpcx

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"

	"github.com/yuhrao/paymentos/internal/platform/authn"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

type ServerOption func(s *Server)

func WithReflection() ServerOption {
	return func(s *Server) {
		reflection.Register(s.server)
	}
}

type Server struct {
	addr         string
	logger       *slog.Logger
	healthServer *health.Server
	server       *grpc.Server
}

func NewServer(addr string, logger *slog.Logger, verifier *authn.Verifier, options ...ServerOption) *Server {
	public := healthpb.Health_ServiceDesc.ServiceName
	s := &Server{
		addr:         addr,
		logger:       logger,
		healthServer: health.NewServer(),
		server: grpc.NewServer(grpc.ChainUnaryInterceptor(
			RequestID, Log(logger), Recover(logger), Errors, verifier.UnaryInterceptor(public),
		)),
	}
	healthpb.RegisterHealthServer(s.server, s.healthServer)
	for _, opt := range options {
		opt(s)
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
