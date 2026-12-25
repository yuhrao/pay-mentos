package connectx

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
)

func TestToError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		code connect.Code
	}{
		{"not found", apperr.ErrNotFound, connect.CodeNotFound},
		{"conflict", apperr.ErrConflict, connect.CodeAlreadyExists},
		{"unauthenticated", apperr.ErrUnauthenticated, connect.CodeUnauthenticated},
		{"forbidden", apperr.ErrForbidden, connect.CodePermissionDenied},
		{"key reused", idempotency.ErrKeyReused, connect.CodeFailedPrecondition},
		{"in progress", idempotency.ErrInProgress, connect.CodeAborted},
		{"deadline", context.DeadlineExceeded, connect.CodeDeadlineExceeded},
		{"canceled", context.Canceled, connect.CodeCanceled},
		{"unknown", errors.New("database password leaked"), connect.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ToError(fmt.Errorf("call wallet: %w", tt.err))
			if err.Code() != tt.code {
				t.Errorf("code = %v, want %v", err.Code(), tt.code)
			}
			if tt.code == connect.CodeInternal && err.Message() != "internal error" {
				t.Errorf("internal message = %q", err.Message())
			}
		})
	}
}

func TestToErrorDetails(t *testing.T) {
	t.Parallel()

	var validation apperr.ValidationError
	validation.Add("amount", "must be positive")
	validation.Add("currency", "must be USD")
	rpcErr := ToError(&validation)
	if rpcErr.Code() != connect.CodeInvalidArgument {
		t.Fatalf("validation code = %v", rpcErr.Code())
	}
	details := rpcErr.Details()
	if len(details) != 1 {
		t.Fatalf("validation details = %d, want 1", len(details))
	}
	msg, err := connectproto.UnmarshalErrorDetail(details[0])
	if err != nil {
		t.Fatal(err)
	}
	badRequest, ok := msg.(*errdetails.BadRequest)
	if !ok {
		t.Fatalf("validation detail = %T", msg)
	}
	fields := badRequest.GetFieldViolations()
	if len(fields) != 2 || fields[0].GetField() != "amount" || fields[1].GetField() != "currency" {
		t.Errorf("field violations = %v", fields)
	}

	rule := apperr.NewRuleError("insufficient_funds", "not enough money")
	msg, err = connectproto.UnmarshalErrorDetail(ToError(rule).Details()[0])
	if err != nil {
		t.Fatal(err)
	}
	info, ok := msg.(*errdetails.ErrorInfo)
	if !ok || info.GetReason() != "insufficient_funds" || info.GetDomain() != Domain {
		t.Errorf("rule detail = %T %v", msg, msg)
	}
}

func TestToErrorPassesConnectErrorsThrough(t *testing.T) {
	t.Parallel()

	want := connect.NewError(connect.CodeResourceExhausted, "slow down")
	if got := ToError(fmt.Errorf("wrapped: %w", want)); got != want {
		t.Errorf("ToError = %p, want original %p", got, want)
	}
}
