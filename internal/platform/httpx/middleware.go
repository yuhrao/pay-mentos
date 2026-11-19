package httpx

import (
	"net/http"
	"slices"
)

type Middleware func(next http.Handler) http.Handler

func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for _, m := range slices.Backward(mw) {
		h = m(h)
	}

	return h
}
