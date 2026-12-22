package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
)

const _maxBodyBytes = 1 << 20 // 1MiB

// WriteJSON sends v as JSON with the given status. It encodes v before writing
// anything, so an encoding bug becomes a clean 500 instead of half a response.
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		Error(w, r, fmt.Errorf("encode response: %w", err))
		return
	}
	writeBody(w, status, body)
}

func writeBody(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

// DecodeJSON reads the request body into dst. It is strict on purpose: one
// JSON value, at most 1 MiB, and no fields that dst doesn't have. Problems
// come back as errors that Error turns into a 400 or a 413.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, _maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}
	// A json.Decoder reads only the first JSON value and silently ignores
	// anything after it (e.g. `{…}{…}`). Decode once more and require io.EOF
	// so requests with trailing data are rejected instead of half-processed.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return badRequest("body must contain a single JSON value")
	}
	return nil
}

type requestError struct {
	status int
	code   string
	msg    string
}

func (e *requestError) Error() string { return e.msg }

func badRequest(msg string) error {
	return &requestError{
		status: http.StatusBadRequest,
		code:   "bad_request",
		msg:    msg,
	}
}

// NewError returns an error that Error sends with exactly this status and
// code. It's for problems with the request itself, like a missing header.
func NewError(status int, code, msg string) error {
	return &requestError{status: status, code: code, msg: msg}
}

func decodeError(err error) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	var sizeErr *http.MaxBytesError

	switch {
	case errors.Is(err, io.EOF):
		return badRequest("body must not be empty")
	case errors.As(err, &syntaxErr):
		return badRequest(fmt.Sprintf("malformed JSON at byte %d", syntaxErr.Offset))
	case errors.Is(err, io.ErrUnexpectedEOF):
		return badRequest("malformed JSON")
	case errors.As(err, &typeErr):
		return badRequest(fmt.Sprintf("field %q must be of type %s", typeErr.Field, typeErr.Type))
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return badRequest(strings.TrimPrefix(err.Error(), "json: "))
	case errors.As(err, &sizeErr):
		msg := fmt.Sprintf("body must be at most %d bytes", sizeErr.Limit)
		return &requestError{
			status: http.StatusRequestEntityTooLarge,
			code:   "body_too_large",
			msg:    msg,
		}
	default:
		return badRequest("invalid JSON body")
	}
}

// Recover turns a panic in a handler into a 500 JSON error, and logs it with
// its stack trace.
func Recover(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				panicked := recover()
				if panicked == nil {
					return
				}
				if panicked == http.ErrAbortHandler {
					panic(panicked)
				}

				logger.ErrorContext(r.Context(), "panic recovered",
					"panic", panicked,
					"stack", string(debug.Stack()),
				)

				writeError(w, r, http.StatusInternalServerError, errorDetail{
					Code:    "internal",
					Message: "internal server error",
				})
			}()

			next.ServeHTTP(w, r)
		})
	}
}
