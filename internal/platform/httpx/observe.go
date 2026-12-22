package httpx

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var _requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "http_request_duration_seconds",
	Help:    "How long HTTP requests took, by method, route and status code.",
	Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
}, []string{"method", "route", "code"})

type routeKey struct{}

// Observe traces each request, and measures it. It must be the outermost
// middleware, so everything inside, like the access log, sees the span.
// A public server passes otelhttp.WithPublicEndpointFn: it starts new
// traces, whatever the client sends.
func Observe(opts ...otelhttp.Option) Middleware {
	opts = append(opts, otelhttp.WithFilter(func(r *http.Request) bool { return !quiet(r) }))
	traced := otelhttp.NewMiddleware("http", opts...)
	return func(next http.Handler) http.Handler {
		return traced(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if quiet(r) {
				next.ServeHTTP(w, r)
				return
			}
			start := time.Now()
			route := new(string)
			rec := &statusRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), routeKey{}, route)))

			if *route == "" {
				*route = "unmatched"
			}
			if rec.status == 0 {
				rec.status = http.StatusOK
			}
			span := trace.SpanFromContext(r.Context())
			span.SetName(r.Method + " " + *route)
			span.SetAttributes(attribute.String("http.route", *route))
			_requestDuration.WithLabelValues(
				r.Method, *route, strconv.Itoa(rec.status),
			).Observe(time.Since(start).Seconds())
		}))
	}
}

// Routes wraps a ServeMux, and tells Observe which pattern matched, like
// /v1/wallets/{id}. With a mux inside a mux, the innermost one wins.
func Routes(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r)
		route, ok := r.Context().Value(routeKey{}).(*string)
		if i := strings.Index(r.Pattern, "/"); ok && *route == "" && i >= 0 {
			*route = r.Pattern[i:]
		}
	})
}

func quiet(r *http.Request) bool {
	switch r.URL.Path {
	case "/healthz", "/readyz", "/metrics":
		return true
	}
	return false
}
