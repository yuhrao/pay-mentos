package transfer

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
)

// Wallet is what the saga needs from the wallet service. Every step is
// idempotent: a transfer's hold ID is its own ID.
type Wallet interface {
	Hold(ctx context.Context, t Transfer) error
	Capture(ctx context.Context, t Transfer) error
	Release(ctx context.Context, t Transfer) error
}

// A Rejection is a step the wallet refused for good, like insufficient
// funds. Any other error might go away.
type Rejection struct {
	Reason string
}

func (r *Rejection) Error() string {
	return "rejected: " + r.Reason
}

// NewWallet returns the wallet service's HoldService, as a Wallet.
func NewWallet(client walletv1connect.HoldServiceClient) Wallet {
	return hold{client}
}

type hold struct {
	client walletv1connect.HoldServiceClient
}

func (h hold) Hold(ctx context.Context, t Transfer) error {
	_, err := h.client.Hold(ctx, &walletv1.HoldRequest{
		HoldId:   t.ID.String(),
		OwnerId:  t.UserID.String(),
		WalletId: t.From.String(),
		Amount:   &walletv1.Money{AmountMinor: t.Amount, Currency: t.Currency},
	})

	return rejection(err)
}

func (h hold) Capture(ctx context.Context, t Transfer) error {
	_, err := h.client.Capture(ctx, &walletv1.CaptureRequest{
		HoldId:     t.ID.String(),
		ToWalletId: t.To.String(),
	})

	return rejection(err)
}

func (h hold) Release(ctx context.Context, t Transfer) error {
	_, err := h.client.Release(ctx, &walletv1.ReleaseRequest{
		HoldId: t.ID.String(),
	})

	return rejection(err)
}

func rejection(err error) error {
	var rpcErr *connect.Error
	if !errors.As(err, &rpcErr) {
		return err
	}
	switch rpcErr.Code() {
	case connect.CodeFailedPrecondition:
		for _, d := range rpcErr.Details() {
			msg, err := connectproto.UnmarshalErrorDetail(d)
			if err != nil {
				continue
			}
			if info, ok := msg.(*errdetails.ErrorInfo); ok {
				return &Rejection{Reason: info.GetReason()}
			}
		}
		return &Rejection{Reason: "failed_precondition"}
	case connect.CodeNotFound:
		return &Rejection{Reason: "wallet_not_found"}
	case connect.CodeInvalidArgument:
		return &Rejection{Reason: "invalid_request"}
	}

	return err
}
