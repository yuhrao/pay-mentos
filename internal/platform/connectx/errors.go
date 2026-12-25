package connectx

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/protobuf/proto"
)

// Domain is the ErrorInfo domain of our errors: with the reason, like
// insufficient_funds, it names an error that clients can branch on.
const Domain = "payments"

// ToError maps an error to a Connect error. It's the only place that knows how
// our errors become RPC errors, like classify does for HTTP. An error that
// already is a Connect error passes through unchanged.
func ToError(err error) *connect.Error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	var valErr *apperr.ValidationError
	var ruleErr *apperr.RuleError

	switch {
	case errors.As(err, &valErr):
		return withDetails(connect.CodeInvalidArgument, err.Error(), fieldViolations(valErr))
	case errors.As(err, &ruleErr):
		return withDetails(connect.CodeFailedPrecondition, err.Error(), &errdetails.ErrorInfo{
			Reason: ruleErr.Code,
			Domain: Domain,
		})
	case errors.Is(err, apperr.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error())
	case errors.Is(err, apperr.ErrConflict):
		return connect.NewError(connect.CodeAlreadyExists, err.Error())
	case errors.Is(err, apperr.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, err.Error())
	case errors.Is(err, apperr.ErrForbidden):
		return connect.NewError(connect.CodePermissionDenied, err.Error())
	case errors.Is(err, idempotency.ErrKeyReused):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error())
	case errors.Is(err, idempotency.ErrInProgress):
		return connect.NewError(connect.CodeAborted, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error())
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err.Error())
	default:
		return connect.NewError(connect.CodeInternal, "internal error")
	}
}

func withDetails(code connect.Code, msg string, details ...proto.Message) *connect.Error {
	rpcErr := connect.NewError(code, msg)
	for _, detail := range details {
		packed, err := connectproto.NewErrorDetail(detail)
		if err != nil {
			return connect.NewError(code, msg)
		}
		rpcErr = rpcErr.WithDetail(packed)
	}
	return rpcErr
}

func fieldViolations(valErr *apperr.ValidationError) *errdetails.BadRequest {
	br := &errdetails.BadRequest{}

	for _, field := range slices.Sorted(maps.Keys(valErr.Fields)) {
		br.FieldViolations = append(br.FieldViolations, &errdetails.BadRequest_FieldViolation{
			Field:       field,
			Description: valErr.Fields[field],
		})
	}

	return br
}

// Errors turns errors returned by handlers into Connect errors. Internal
// errors are logged, and the client only sees a generic message.
func Errors(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		err := next(ctx, spec, stream)
		if err == nil {
			return nil
		}

		rpcErr := ToError(err)
		if rpcErr.Code() == connect.CodeInternal {
			slog.ErrorContext(ctx, "rpc failed", "err", err)
		}
		return rpcErr
	}
}
