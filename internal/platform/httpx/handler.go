package httpx

import (
	"net/http"
	"strconv"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

func (f HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := f(w, r); err != nil {
		Error(w, r, err)
	}
}

func QueryInt(r *http.Request, key string, def int) (int, error) {
	s := r.URL.Query().Get(key)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		var vErr apperr.ValidationError
		vErr.Add(key, "must be a whole number")
		return 0, vErr.Err()
	}

	return n, nil
}
