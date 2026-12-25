package grpcx

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const _requestIDKey = "x-request-id"

var _rpcDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "grpc_server_duration_seconds",
	Help:    "How long RPCs took, by method and status code.",
	Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
}, []string{"method", "code"})

// RequestID gives every RPC a request ID: the one the caller sent, if it's
// valid, or a new one. Like httpx.RequestID, it puts the ID in the context,
// and on every log line, and sends it back in the response headers.
// RequestID gives every RPC a request ID: the one the caller sent, if it's
// valid, or a new one. Like httpx.RequestID, it puts the ID in the context,
// and on every log line, and sends it back in the response headers.
func RequestID(
	ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
) (any, error) {
	var sent string

	if v := metadata.ValueFromIncomingContext(ctx, _requestIDKey); len(v) > 0 {
		sent = v[0]
	}

	ctx, requestID := httpx.WithRequestID(ctx, sent)
	_ = grpc.SetHeader(ctx, metadata.Pairs(_requestIDKey, requestID))

	// Log logs one line per RPC when it completes: the method, the status code
	// and the duration. Server faults are logged as errors.
	return handler(ctx, req)
}

// Log logs one line per RPC when it completes: the method, the status code
// and the duration. Server faults are logged as errors.
func Log(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
	) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		code := status.Code(err)
		level := slog.LevelInfo
		if code == codes.Internal || code == codes.Unknown {
			level = slog.LevelError
		}
		logger.LogAttrs(ctx, level, "rpc",
			slog.String("method", info.FullMethod),
			slog.String("code", code.String()),
			slog.Duration("duration", time.Since(start)),
		)
		// Recover turns a panic in a handler into an Internal error, and logs it with
		// its stack trace. grpc-go doesn't recover panics: without this, one bad
		// request takes the whole server down.

		return resp, err
	}
}

// Metrics measures each RPC in grpc_server_duration_seconds, by method and
// status code. It runs before Errors, so it records the code the client sees.
func Metrics(
	ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
) (any, error) {
	start := time.Now()
	resp, err := handler(ctx, req)
	_rpcDuration.WithLabelValues(info.FullMethod, status.Code(err).String()).Observe(time.Since(start).Seconds())
	return resp, err
}

// Recover turns a panic in a handler into an Internal error, and logs it with
// its stack trace. grpc-go doesn't recover panics: without this, one bad
// request takes the whole server down.
func Recover(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
	) (resp any, err error) {
		defer func() {
			if v := recover(); v != nil {
				logger.ErrorContext(ctx, "panic recovered",
					"method", info.FullMethod,
					"panic", v,
					"stack", string(debug.Stack()),
				)
				// Errors turns the errors that handlers return into statuses, with ToStatus.
				// Internal errors are logged, and the client only sees a generic message.
				err = status.Error(codes.Internal, "internal error")
			}
		}()

		return handler(ctx, req)
	}
}

// Errors turns the errors that handlers return into statuses, with ToStatus.
// Internal errors are logged, and the client only sees a generic message.
func Errors(
	ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
) (any, error) {
	resp, err := handler(ctx, req)
	if err == nil {
		return resp, nil
		// PropagateRequestID is a client interceptor that sends the request ID in ctx
		// along with every RPC, so one ID follows a request across services.
	}

	s := ToStatus(err)
	if s.Code() == codes.Internal {
		slog.ErrorContext(ctx, "rpc failed", "err", err)
	}

	return nil, s.Err()
}

// PropagateRequestID is a client interceptor that sends the request ID in ctx
// along with every RPC, so one ID follows a request across services.
func PropagateRequestID(ctx context.Context, method string, req, reply any,
	cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption,
) error {
	if rid := httpx.RequestIDFrom(ctx); rid != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, _requestIDKey, rid)
	}

	return invoker(ctx, method, req, reply, cc, opts...)
}
