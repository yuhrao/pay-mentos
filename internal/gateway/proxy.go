package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func newProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
			pr.Out.Header.Set(httpx.RequestIDHeader, httpx.RequestIDFrom(pr.In.Context()))
		},
		// A span for each call upstream, and the trace context in its headers.
		Transport: otelhttp.NewTransport(&http.Transport{
			DialContext: (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			// Default keeps only 2 conns per host
			MaxIdleConns:          100,
			MaxIdleConnsPerHost:   100,
			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		}),
		ModifyResponse: func(r *http.Response) error {
			r.Header.Del(httpx.RequestIDHeader)
			return nil
		},
		ErrorHandler: proxyErrorHandler,
	}
}

func proxyErrorHandler(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		httpx.Error(w, r, errUpstreamTimeout)
	case errors.Is(err, context.Canceled):
	// Client hung up: no one to answer
	default:
		slog.WarnContext(r.Context(), "upstream unavailable", "err", err)
		httpx.Error(w, r, fmt.Errorf("%w: %v", errUpstreamDown, err))
	}
}
