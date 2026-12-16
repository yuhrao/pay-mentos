package httpx

import (
	"net/http"
	"slices"
)

// Middleware wraps a handler to add behavior around every request.
type Middleware func(next http.Handler) http.Handler

// Chain wraps h in mw. The first middleware is the outermost: it sees the
// request first, and the response last.
func Chain(handler http.Handler, middlewares ...Middleware) http.Handler {
	for _, middleware := range slices.Backward(middlewares) {
		handler = middleware(handler)
	}

	return handler
}
