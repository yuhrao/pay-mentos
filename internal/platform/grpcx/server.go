// Package grpcx runs our gRPC servers the same way everywhere: // interceptors, health checks and graceful shutdown.
package grpcx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/authn"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	grpchealth "google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"
)

// ServerOption configures a gRPC server at construction: the options
// NewServer takes.
type ServerOption func(s *Server)

// WithReflection serves the gRPC reflection API, so tools like grpcurl can
// discover the services. For development, never production.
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

// WithTransportCreds secures the server's connections: mTLS between our
// services, or insecure.NewCredentials() in tests.
func WithTransportCreds(creds credentials.TransportCredentials) ServerOption {
	return func(s *Server) {
		s.creds = creds
	}
}

// WithInterceptor adds an interceptor to run after the errors, and before the
// tokens, on every RPC: the service's own, like mTLS authorization.
func WithInterceptor(ic grpc.UnaryServerInterceptor) ServerOption {
	return func(s *Server) {
		s.interceptors = append(s.interceptors, ic)
	}
}

// WithoutMetrics drops the built-in Metrics interceptor, on a server that
// measures its RPCs itself.
func WithoutMetrics() ServerOption {
	return func(s *Server) {
		s.withMetrics = false
	}
}

// Server is a gRPC server, built from the same parts everywhere:
// interceptors, health checks, and a graceful shutdown.
type Server struct {
	addr           string
	logger         *slog.Logger
	healthServer   *grpchealth.Server
	server         *grpc.Server
	creds          credentials.TransportCredentials
	interceptors   []grpc.UnaryServerInterceptor
	withMetrics    bool
	public         []string // services that skip access tokens: machines call them
	withReflection bool
}

// NewServer returns a gRPC server, its interceptors outermost first: request
// IDs, logging, RPC metrics, panic recovery, error mapping, the options',
// and then the access token check. WithoutMetrics drops the metrics. verifier checks every RPC's token, except the services
// named public and the health check.
func NewServer(addr string, logger *slog.Logger, verifier *authn.Verifier, options ...ServerOption) *Server {
	s := &Server{
		addr:         addr,
		logger:       logger,
		healthServer: grpchealth.NewServer(),
		public:       []string{healthpb.Health_ServiceDesc.ServiceName},
		withMetrics:  true,
	}
	// Options first: they may add public services, and need the server below.
	for _, opt := range options {
		opt(s)
	}

	chain := []grpc.UnaryServerInterceptor{RequestID, Log(logger), Metrics, Recover(logger), Errors}
	if !s.withMetrics {
		chain = append(chain[:2], chain[3:]...)
	}
	chain = append(chain, s.interceptors...)
	chain = append(chain, verifier.UnaryInterceptor(s.public...))

	grpcServerOpts := []grpc.ServerOption{
		grpc.Creds(s.creds),
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(chain...),
		// A client keeps its connections for as long as it can, and nothing
		// makes it look for new servers until one closes. Closing each after
		// thirty seconds or so gets new replicas their share of calls, and
		// the grace lets calls in flight finish.
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionAge:      30 * time.Second,
			MaxConnectionAgeGrace: 10 * time.Second,
		}),
	}

	s.server = grpc.NewServer(grpcServerOpts...)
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

// Start listens on the server's address and serves there until Stop. A
// listen failure is returned; a serve failure is only logged, since the
// listener is already up and the owner is the process that called Start.
func (s *Server) Start() error {
	// A server built without transport credentials would serve in plaintext.
	if s.creds == nil {
		return fmt.Errorf("grpc %s: no transport credentials; pass WithTransportCreds, or insecure.NewCredentials() for a plaintext server", s.addr)
	}

	lis, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("grpc listen %s: %w", s.addr, err)
	}

	go func() {
		s.logger.Info("grpc server listening", "addr", lis.Addr().String())
		if err := s.server.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			s.logger.Error("grpc server failed", "err", err)
		}
	}()

	return nil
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
