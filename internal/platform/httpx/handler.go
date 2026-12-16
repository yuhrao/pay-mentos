package httpx

import (
	"net/http"
	"strconv"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

// HandlerFunc is an HTTP handler that returns its error instead of writing it.
// The error goes to the client through Error, like every other error. Only
// return one before writing anything to w.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

func (fn HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := fn(w, r); err != nil {
		Error(w, r, err)
	}
}

// QueryInt returns the query parameter key as an int, or def if it's absent.
// A value that isn't a whole number is a validation error on that parameter.
func QueryInt(r *http.Request, key string, def int) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def, nil
	}
	number, err := strconv.Atoi(raw)
	if err != nil {
		var VEError apperr.ValidationError
		VEError.Add(key, "must be a whole number")
		return 0, VEError.Err()
	}

	return number, nil
}
