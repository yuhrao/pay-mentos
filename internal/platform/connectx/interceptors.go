// Package connectx provides the shared Connect RPC interceptors.
package connectx

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
)

const _requestIDKey = "x-request-id"

var _rpcDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "connect_server_duration_seconds",
	Help:    "How long RPCs took, by method and status code.",
	Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
}, []string{"method", "code"})

// Metrics measures each RPC in connect_server_duration_seconds, by method and
// status code. It runs before Errors, so it records the code the client sees.
func Metrics(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		start := time.Now()
		err := next(ctx, spec, stream)
		code := "OK"
		if err != nil {
			code = connect.CodeOf(err).String()
		}
		_rpcDuration.WithLabelValues(spec.Procedure, code).Observe(time.Since(start).Seconds())
		return err
	}
}

// Recover turns a panic in a handler into an Internal error and logs its stack.
// The surrounding HTTP server remains a final recovery boundary.
func Recover(logger *slog.Logger) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) (err error) {
			defer func() {
				if v := recover(); v != nil {
					logger.ErrorContext(ctx, "panic recovered",
						"method", spec.Procedure,
						"panic", v,
						"stack", string(debug.Stack()),
					)
					err = connect.NewError(connect.CodeInternal, "internal error")
				}
			}()
			return next(ctx, spec, stream)
		}
	}
}

// PropagateRequestID sends the request ID in ctx with every RPC, so one ID
// follows a request across services.
func PropagateRequestID(next connect.ClientFunc) connect.ClientFunc {
	return func(ctx context.Context, spec connect.Spec) (connect.ClientStream, error) {
		info, ok := connect.CallInfoForClientContext(ctx)
		if ok {
			if requestID := httpx.RequestIDFrom(ctx); requestID != "" {
				info.RequestHeader().Set(_requestIDKey, requestID)
			}
		}
		return next(ctx, spec)
	}
}
