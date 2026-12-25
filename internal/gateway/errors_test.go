package gateway

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
)

func TestFromRPC(t *testing.T) {
	t.Parallel()

	invalid := connect.NewError(connect.CodeInvalidArgument, "invalid input: amount")
	if d, err := connectproto.NewErrorDetail(&errdetails.BadRequest{FieldViolations: []*errdetails.BadRequest_FieldViolation{
		{Field: "amount", Description: "must be positive"},
	}}); err == nil {
		invalid = invalid.WithDetail(d)
	}
	broke := connect.NewError(connect.CodeFailedPrecondition, "insufficient funds")
	if d, err := connectproto.NewErrorDetail(&errdetails.ErrorInfo{Reason: "insufficient_funds", Domain: "payments"}); err == nil {
		broke = broke.WithDetail(d)
	}

	tests := []struct {
		name   string
		err    error
		status int
		body   string // a part of the JSON the client gets
	}{
		{"invalid", invalid, 422, `"fields":{"amount":"must be positive"}`},
		{"rule", broke, 422, `"code":"insufficient_funds"`},
		{"not found", connect.NewError(connect.CodeNotFound, "wallet not found"), 404, `"code":"not_found"`},
		{"deadline", connect.NewError(connect.CodeDeadlineExceeded, "too slow"), 504, `"code":"upstream_timeout"`},
		{"unavailable", connect.NewError(connect.CodeUnavailable, "connection refused"), 502, `"code":"upstream_unavailable"`},
		{"internal", connect.NewError(connect.CodeInternal, "boom"), 500, `"code":"internal"`},
		{"conflict", connect.NewError(connect.CodeAlreadyExists, "exists"), 409, `"code":"conflict"`},
		{"in progress", connect.NewError(connect.CodeAborted, "in flight"), 409, `"code":"request_in_progress"`},
		{"unauthenticated", connect.NewError(connect.CodeUnauthenticated, "no token"), 401, `"code":"unauthenticated"`},
		{"forbidden", connect.NewError(connect.CodePermissionDenied, "no"), 403, `"code":"forbidden"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rr := httptest.NewRecorder()
			httpx.Error(rr, httptest.NewRequest("GET", "/", nil), fromRPC(tt.err))
			if rr.Code != tt.status || !strings.Contains(rr.Body.String(), tt.body) {
				t.Errorf("got %d %s, want %d with %s", rr.Code, rr.Body, tt.status, tt.body)
			}
		})
	}
}

func TestFromRPCPassesThroughOtherErrors(t *testing.T) {
	t.Parallel()

	if got := fromRPC(errors.New("plain")); got.Error() != "plain" {
		t.Errorf("fromRPC(plain) = %v", got)
	}
	if got := fromRPC(nil); got != nil {
		t.Errorf("fromRPC(nil) = %v", got)
	}
}
