package httpx_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
)

type errorResponse struct {
	Error struct {
		Code      string            `json:"code"`
		Message   string            `json:"message"`
		RequestID string            `json:"request_id,omitempty"`
		Fields    map[string]string `json:"fields,omitempty"`
	} `json:"error"`
}

func decodeError(t *testing.T, rr *httptest.ResponseRecorder) errorResponse {
	t.Helper()
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var body errorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rr.Body, err)
	}

	return body
}

func TestError(t *testing.T) {
	VEError := &apperr.ValidationError{}
	VEError.Add("amount", "must be positive")
	broke := apperr.NewRuleError("insufficient_funds", "insufficient funds")

	testCases := []struct {
		desc    string
		err     error
		status  int
		code    string
		message string
	}{
		{"not found", fmt.Errorf("account 42: %w", apperr.ErrNotFound), http.StatusNotFound, "not_found", "account 42: not found"},
		{"conflict", fmt.Errorf("wallet exists: %w", apperr.ErrConflict), http.StatusConflict, "conflict", "wallet exists: conflict"},
		{"unauthenticated", fmt.Errorf("%w: bad token", apperr.ErrUnauthenticated), http.StatusUnauthorized, "unauthenticated", "unauthenticated: bad token"},
		{"validation", VEError.Err(), http.StatusUnprocessableEntity, "invalid_input", "invalid input: amount"},
		{"internal", errors.New("dial tcp 10.0.0.7:5432: refused"), http.StatusInternalServerError, "internal", "internal server error"},
		{"rule", fmt.Errorf("wallet 42: %w", broke), http.StatusUnprocessableEntity, "insufficient_funds", "wallet 42: insufficient funds"},
	}
	for _, TC := range testCases {
		t.Run(TC.desc, func(t *testing.T) {
			rr := httptest.NewRecorder()
			httpx.Error(rr, httptest.NewRequest("GET", "/", nil), TC.err)

			if rr.Code != TC.status {
				t.Errorf("status = %d, want %d", rr.Code, TC.status)
			}

			body := decodeError(t, rr)
			if body.Error.Code != TC.code || body.Error.Message != TC.message {
				t.Errorf("got %q %q, want %q %q", body.Error.Code, body.Error.Message, TC.code, TC.message)
			}
		})
	}
}
