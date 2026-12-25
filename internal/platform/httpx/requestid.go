package httpx

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/logging"
)

// RequestIDHeader carries a request's ID between services, and back to clients.
const RequestIDHeader = "X-Request-ID"

type requestIdKey struct{}

// RequestID gives every request an ID. It keeps a valid ID sent by the caller,
// so one ID can follow a request across services, and makes a new one
// otherwise. The ID goes into the context, onto every log line, and back to
// the client in the response header.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, id := WithRequestID(r.Context(), r.Header.Get(RequestIDHeader))

		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// WithRequestID returns a copy of ctx that carries a request ID, and the ID:
// id if it's valid, or a new one. Other transports, like Connect RPC, use it too, so
// a request keeps its ID wherever it goes.
func WithRequestID(ctx context.Context, existingID string) (context.Context, string) {
	var requestID string
	if !validRequestID(existingID) {
		requestID = rand.Text()
	} else {
		requestID = existingID
	}
	ctx = context.WithValue(ctx, requestIdKey{}, requestID)
	ctx = logging.With(ctx, slog.String("request_id", requestID))

	return ctx, requestID
}

// RequestIDFrom returns the ID of the request that ctx belongs to, or "".
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIdKey{}).(string)
	return id
}

func validRequestID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}

	for _, char := range id {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9', char == '-', char == '_':
		default:
			return false
		}
	}

	return true
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (rec *statusRecorder) WriteHeader(status int) {
	if rec.status == 0 {
		rec.status = status
	}

	rec.ResponseWriter.WriteHeader(status)
}

func (rec *statusRecorder) Write(data []byte) (int, error) {
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	written, err := rec.ResponseWriter.Write(data)
	rec.bytes += written
	return written, err
}

// Flush forwards to the wrapped writer, so streaming responses, like
// gRPC-compatible RPCs, get through the recorder.
func (rec *statusRecorder) Flush() {
	_ = http.NewResponseController(rec.ResponseWriter).Flush()
}

func (rec *statusRecorder) Unwrap() http.ResponseWriter {
	return rec.ResponseWriter
}

// AccessLog logs one line per request when it completes: the method, path,
// status, duration and response size. Server errors are logged as errors.
func AccessLog(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if quiet(r) {
				next.ServeHTTP(w, r)
				return
			}
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)

			if rec.status == 0 {
				rec.status = http.StatusOK
			}

			level := slog.LevelInfo
			if rec.status >= 500 {
				level = slog.LevelError
			}

			logger.LogAttrs(r.Context(), level, "request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", rec.status),
				slog.Duration("duration", time.Since(start)),
				slog.Int("bytes", rec.bytes),
			)
		})
	}
}
