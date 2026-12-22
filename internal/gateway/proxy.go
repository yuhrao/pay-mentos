package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

var _buffers httputil.BufferPool = &bufferPool{sync.Pool{New: func() any {
	b := make([]byte, 32<<10)
	return &b
}}}

type bufferPool struct {
	pool sync.Pool
}

// Get implements [httputil.BufferPool].
func (p *bufferPool) Get() []byte {
	return *p.pool.Get().(*[]byte)
}

// Put implements [httputil.BufferPool].
func (p *bufferPool) Put(b []byte) {
	p.pool.Put(&b)
}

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
		BufferPool:   _buffers,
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
		// The details, like an internal address, are for our logs only.
		httpx.Error(w, r, errUpstreamDown)
	}
}
