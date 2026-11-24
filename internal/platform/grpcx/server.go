package grpcx

import (
	"log/slog"

	"github.com/yuhrao/paymentos/internal/platform/authn"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

type ServerOption func(s *Server)

type Server struct {
	interceptors []grpc.UnaryServerInterceptor
	healthServer *health.Server
	server       *grpc.Server
}

func NewServer(logger *slog.Logger, verifier authn.Verifier, options ...ServerOption) *Server {
	public := healthpb.Health_ServiceDesc.ServiceName

	// chain := append([]grpc.UnaryServerInterceptor{
	// 	RequestID, Log(logger), Recover(logger), Errors,
	// }, interceptors...)

	// server := grpc.NewServer(grpc.ChainUnaryInterceptor(chain...))

	return &Server{
		interceptors: []grpc.UnaryServerInterceptor{RequestID, Log(logger), Recover(logger), Errors, verifier.UnaryInterceptor(public)},
	}
}

func (s *Server) RegisterServerService(registerFn func(grpcSrv *grpc.Server)) {
	registerFn(s.server)
}

func (s *Server) Start() {
	public := healthpb.Health_ServiceDesc.ServiceName

	server := grpc.NewServer(grpc.ChainUnaryInterceptor(s.interceptors...))

	healthSrv := health.NewServer()
	healthpb.RegisterHealthServer(server, healthSrv)

	if cfg.Env == "development" {
		reflection.Register(server)
	}

	s.healthServer = healthSrv
	s.server = server
}
