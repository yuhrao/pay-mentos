package gateway

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
)

//go:embed ratelimit.lua
var _tokenBucketLuaRawScript string

var _tokenBucketScript = redis.NewScript(_tokenBucketLuaRawScript)

// A Limiter allows each client limit requests per period. Its buckets live in
// Redis, so every gateway instance shares them.
type Limiter struct {
	rdb    *redis.Client
	limit  int
	period time.Duration
}

// NewLimiter returns a Limiter that keeps its buckets in rdb.
func NewLimiter(rdb *redis.Client, limit int, period time.Duration) *Limiter {
	return &Limiter{
		rdb:    rdb,
		limit:  limit,
		period: period,
	}
}

// A Decision is the limiter's answer for one request.
type Decision struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

func (l *Limiter) Allow(ctx context.Context, key string) (Decision, error) {
	res, err := _tokenBucketScript.Run(ctx, l.rdb, []string{"ratelimit:" + key},
		l.limit, l.period.Milliseconds()).Int64Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("rate limit %s: %w", key, err)
	}

	return Decision{
		Allowed:    res[0] == 1,
		Remaining:  int(res[1]),
		RetryAfter: time.Duration(res[2]) * time.Millisecond,
	}, nil
}

func (l *Limiter) Middleware(key func(*http.Request) string) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			decision, err := l.Allow(r.Context(), key(r))
			if err != nil {
				// Fail open: Redis being down mustn't take the whole API down
				slog.WarnContext(r.Context(), "rate limiter unavailable, request allowed", "err", err)
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(l.limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(decision.Remaining))
			if !decision.Allowed {
				secs := math.Ceil(decision.RetryAfter.Seconds())
				w.Header().Set("Retry-After", strconv.Itoa(int(secs)))
				httpx.Error(w, r, errRateLimited)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	return "ip:" + ip
}

func userID(r *http.Request) string {
	id, _ := authn.UserID(r.Context())
	return "user:" + id.String()
}
