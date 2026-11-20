package httpx

import (
	"net/http"
	"strconv"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

func (fn HandlerFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := fn(w, r); err != nil {
		Error(w, r, err)
	}
}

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
