package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	RequestID string            `json:"request_id,omitempty"`
	Fields    map[string]string `json:"fields,omitempty"`
}

func classify(err error) (int, string) {
	var reqErr *requestError
	var VEError *apperr.ValidationError
	var ruleErr *apperr.RuleError

	switch {
	case errors.As(err, &reqErr):
		return reqErr.status, reqErr.code
	case errors.As(err, &VEError):
		return http.StatusUnprocessableEntity, "invalid_input"
	case errors.As(err, &ruleErr):
		return http.StatusUnprocessableEntity, ruleErr.Code
	case errors.Is(err, apperr.ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, apperr.ErrConflict):
		return http.StatusConflict, "conflict"
	case errors.Is(err, apperr.ErrUnauthenticated):
		return http.StatusUnauthorized, "unauthenticated"
	case errors.Is(err, apperr.ErrForbidden):
		return http.StatusForbidden, "forbidden"

	default:
		return http.StatusInternalServerError, "internal"
	}
}

func Error(w http.ResponseWriter, r *http.Request, err error) {
	status, code := classify(err)
	detail := errorDetail{Code: code, Message: err.Error()}
	if VEError, ok := errors.AsType[*apperr.ValidationError](err); ok {
		detail.Fields = VEError.Fields
	}
	if status >= 500 {
		slog.ErrorContext(r.Context(), "request failed", "err", err)
		detail.Message = "internal server error"
	}

	writeError(w, r, status, detail)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, detail errorDetail) {
	detail.RequestID = RequestIDFrom(r.Context())
	body, _ := json.Marshal(errorBody{Error: detail})
	writeBody(w, status, body)
}

func NotFound(w http.ResponseWriter, r *http.Request) {
	Error(w, r, fmt.Errorf("route %w", apperr.ErrNotFound))
}
