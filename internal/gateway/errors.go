package gateway

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
)

var (
	errRateLimited = httpx.NewError(http.StatusTooManyRequests, "rate_limited",
		"too many requests, please try again after Retry-After seconds")
	errUpstreamTimeout = httpx.NewError(http.StatusGatewayTimeout, "upstream_timeout",
		"the service took too long to answer")
	errUpstreamDown = httpx.NewError(http.StatusBadGateway, "upstream_unavailable",
		"the service is unavailable, try again later")
)

var _fromCode = map[connect.Code]struct {
	status int
	code   string
}{
	connect.CodeInvalidArgument:    {http.StatusUnprocessableEntity, "invalid_input"},
	connect.CodeFailedPrecondition: {http.StatusUnprocessableEntity, "failed_precondition"},
	connect.CodeNotFound:           {http.StatusNotFound, "not_found"},
	connect.CodeAlreadyExists:      {http.StatusConflict, "conflict"},
	connect.CodeAborted:            {http.StatusConflict, "request_in_progress"},
	connect.CodeUnauthenticated:    {http.StatusUnauthorized, "unauthenticated"},
	connect.CodePermissionDenied:   {http.StatusForbidden, "forbidden"},
}

func fromRPC(err error) error {
	var rpcErr *connect.Error
	if !errors.As(err, &rpcErr) {
		return err
	}

	switch rpcErr.Code() {
	case connect.CodeDeadlineExceeded:
		return errUpstreamTimeout
	case connect.CodeUnavailable:
		slog.Warn("wallet unavailable", "err", rpcErr.Message())
		return fmt.Errorf("%w: %s", errUpstreamDown, rpcErr.Message())
	}

	to, known := _fromCode[rpcErr.Code()]
	if !known {
		return fmt.Errorf("rpc: %s: %s", rpcErr.Code(), rpcErr.Message())
	}

	for _, d := range rpcErr.Details() {
		msg, err := connectproto.UnmarshalErrorDetail(d)
		if err != nil {
			continue
		}
		switch d := msg.(type) {
		case *errdetails.BadRequest:
			var v apperr.ValidationError
			for _, f := range d.GetFieldViolations() {
				v.Add(f.GetField(), f.GetDescription())
			}
			if err := v.Err(); err != nil {
				return err
			}
		case *errdetails.ErrorInfo:
			to.code = d.GetReason()
		}
	}

	return httpx.NewError(to.status, to.code, rpcErr.Message())
}
