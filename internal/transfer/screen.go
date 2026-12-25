package transfer

import (
	"context"
	"log/slog"
	"time"

	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"github.com/yuhrao/paymentos/internal/fx"
	"github.com/yuhrao/paymentos/internal/transfer/risk"
)

// A Screener decides whether a transfer may go ahead.
type Screener interface {
	Screen(ctx context.Context, t Transfer) (risk.Assessment, error)
}

var _ Screener = &RiskScreener{}

// RiskScreener gathers a transfer's signals, then asks the risk engine.
type RiskScreener struct {
	engine   *risk.Engine
	velocity *risk.Velocity
	wallets  walletv1connect.HoldServiceClient
	store    *Store
	rates    fx.Provider
	logger   *slog.Logger
}

// NewRiskScreener returns a RiskScreener.
func NewRiskScreener(
	engine *risk.Engine, velocity *risk.Velocity, wallets walletv1connect.HoldServiceClient,
	store *Store, rates fx.Provider, logger *slog.Logger,
) *RiskScreener {
	return &RiskScreener{
		engine:   engine,
		velocity: velocity,
		wallets:  wallets,
		store:    store,
		rates:    rates,
		logger:   logger,
	}
}

func (s *RiskScreener) Screen(ctx context.Context, t Transfer) (risk.Assessment, error) {
	amount, err := s.inDollars(ctx, t)
	if err != nil {
		return risk.Assessment{}, err
	}

	resp, err := s.wallets.DescribeWallet(ctx, &walletv1.DescribeWalletRequest{
		WalletId: t.To.String(),
	})
	if err != nil {
		return risk.Assessment{}, rejection(err)
	}

	paid, err := s.store.PaidBefore(ctx, t.UserID, t.To)
	if err != nil {
		return risk.Assessment{}, rejection(err)
	}

	signals := risk.Signals{
		Amount:         amount,
		ReceiverFrozen: resp.GetWallet().Frozen,
		ReceiverAge:    time.Since(resp.GetWallet().GetCreateTime().AsTime()),
		PaidBefore:     paid,
	}
	signals.Recent, err = s.velocity.Record(ctx, t.UserID, t.ID, amount)
	if err != nil {
		s.logger.WarnContext(ctx, "velocity unavailable", "transfer", t.ID, "err", err)
		signals.RecentUnknown = true
	}

	return s.engine.Evaluate(signals), nil
}

func (s *RiskScreener) inDollars(ctx context.Context, t Transfer) (int64, error) {
	if t.Currency == "USD" {
		return t.Amount, nil
	}

	rate, err := s.rates.Rate(ctx, t.Currency, "USD")
	if err != nil {
		return 0, err
	}
	return fx.Convert(t.Amount, t.Currency, "USD", rate, fx.Up)
}
