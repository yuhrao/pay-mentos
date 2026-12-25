package transfer

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
)

// failing answers every HoldService call with err.
type failing struct{ err error }

func (f failing) Hold(context.Context, *walletv1.HoldRequest) (*walletv1.HoldResponse, error) {
	return nil, f.err
}

func (f failing) Capture(context.Context, *walletv1.CaptureRequest) (*walletv1.CaptureResponse, error) {
	return nil, f.err
}

func (f failing) Release(context.Context, *walletv1.ReleaseRequest) (*walletv1.ReleaseResponse, error) {
	return nil, f.err
}

func (f failing) DescribeWallet(context.Context, *walletv1.DescribeWalletRequest) (*walletv1.DescribeWalletResponse, error) {
	return nil, f.err
}

func TestRejection(t *testing.T) {
	t.Parallel()

	withReason := connect.NewError(connect.CodeFailedPrecondition, "not enough")
	if d, err := connectproto.NewErrorDetail(&errdetails.ErrorInfo{Reason: "insufficient_funds", Domain: "payments"}); err == nil {
		withReason = withReason.WithDetail(d)
	}

	tests := []struct {
		name   string
		err    error
		reason string // empty: the error passes through unchanged
	}{
		{"insufficient funds", fmt.Errorf("hold: %w", withReason), "insufficient_funds"},
		{"rule without detail", connect.NewError(connect.CodeFailedPrecondition, "no"), "failed_precondition"},
		{"not found", connect.NewError(connect.CodeNotFound, "no wallet"), "wallet_not_found"},
		{"invalid", connect.NewError(connect.CodeInvalidArgument, "bad"), "invalid_request"},
		{"unavailable", connect.NewError(connect.CodeUnavailable, "down"), ""},
		{"plain error", errors.New("plain"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := rejection(tt.err)
			if tt.reason == "" {
				if got != tt.err {
					t.Errorf("rejection = %v, want the error unchanged", got)
				}
				return
			}
			var rej *Rejection
			if !errors.As(got, &rej) || rej.Reason != tt.reason {
				t.Errorf("rejection = %v, want reason %q", got, tt.reason)
			}
		})
	}
}

var _ walletv1connect.HoldServiceHandler = failing{}
