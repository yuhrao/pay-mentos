package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yuhrao/paymentos/internal/platform/httpx"
)

func TestDecodeJSON(t *testing.T) {
	testCases := []struct {
		desc   string
		body   string
		status int
		want   string
	}{
		{"valid", `{"amount": 500}`, http.StatusOK, ""},
		{"empty", ``, http.StatusBadRequest, "body must not be empty"},
		{"malformed", `{"amount": 5`, http.StatusBadRequest, "malformed JSON"},
		{"wrong type", `{"amount": "500"}`, http.StatusBadRequest, `field "amount" must be of type int64`},
		{"unknown field", ``, http.StatusBadRequest, "body must not be empty"},
		{"unknown key", `{"amount": 500, "amout": 5}`, http.StatusBadRequest, `unknown field "amout"`},
		{"two values", `{"amount": 1}{"amount": 2}`, http.StatusBadRequest, `body must contain a single JSON value`},
		{"too large", `{"amount": 1, "pad": "` + strings.Repeat("x", 2<<20) + `"}`, http.StatusRequestEntityTooLarge, `body must be at most 1048576 bytes`},
	}
	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Amount int64 `json:"amount"`
				}

				if err := httpx.DecodeJSON(w, r, &in); err != nil {
					httpx.Error(w, r, err)
					return
				}
				httpx.WriteJSON(w, r, http.StatusOK, in)
			})

			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest("POST", "/", strings.NewReader(tC.body)))

			if rr.Code != tC.status {
				t.Fatalf("status = %d, want %d", rr.Code, tC.status)
			}
			if tC.status != 200 {
				if got := decodeError(t, rr).Error.Message; got != tC.want {
					t.Errorf("message = %q, want %q", got, tC.want)
				}
			}
		})
	}
}
