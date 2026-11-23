package grpcx

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const requestIDKey = "x-request-id"

func NewServer(logger *slog.Logger, interceptors ...grpc.UnaryServerInterceptor) *grpc.Server {
	chain := append([]grpc.UnaryServerInterceptor{
		RequestID, Log(logger), Recover(logger), Errors,
	}, interceptors...)

	return grpc.NewServer(grpc.ChainUnaryInterceptor(chain...))
}

func RequestID(
	ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
) (any, error) {
	var sent string

	if v := metadata.ValueFromIncomingContext(ctx, requestIDKey); len(v) > 0 {
		sent = v[0]
	}

	ctx, requestID := httpx.WithRequestID(ctx, sent)
	grpc.SetHeader(ctx, metadata.Pairs(requestIDKey, requestID))

	return handler(ctx, req)
}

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

		return resp, err
	}
}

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
				err = status.Error(codes.Internal, "internal error")
			}
		}()

		return handler(ctx, req)
	}
}

func Errors(
	ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler,
) (any, error) {
	resp, err := handler(ctx, req)
	if err == nil {
		return resp, nil
	}

	s := ToStatus(err)
	if s.Code() == codes.Internal {
		slog.ErrorContext(ctx, "rpc failed", "err", err)
	}

	return nil, s.Err()
}

func Shutdown(ctx context.Context, grpcServer *grpc.Server) {
	done := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		grpcServer.Stop()

	}
}
