package wallet

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/yuhrao/paymentos/internal/fx"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
)

const (
	FXAccount     = "fx"
	FXFeesAccount = "fx_fees"
)

type FXQuote = walletdb.FxQuote

var (
	ErrQuoteNotFound = fmt.Errorf("quote %w", apperr.ErrNotFound)
	ErrQuoteExpired  = apperr.NewRuleError("quote_expired", "quote expired, ask for a new one")
	ErrQuoteUsed     = apperr.NewRuleError("quote_used", "quote already used")
	ErrNoWallet      = apperr.NewRuleError("wallet_required", "open a wallet in that currency first")
)

type FX struct {
	Rates    fx.Provider
	QuoteTTL time.Duration
	FeeBps   int64
}

func (svc *Service) WithFX(fx FX) *Service {
	c := *svc
	c.fx = fx
	return &c
}

type QuoteRequest struct {
	From       string `json:"from"`
	To         string `json:"to"`
	SellAmount int64  `json:"sell_amount"`
	BuyAmount  int64  `json:"buy_amount"`
}

// Quote prices a conversion for owner, at the provider's rate plus our fee,
// and keeps the price for QuoteTTL: the owner can take it, once.
func (svc *Service) Quote(ctx context.Context, owner uuid.UUID, req QuoteRequest) (FXQuote, error) {
	var VEError apperr.ValidationError
	for field, currency := range map[string]string{"from": req.From, "to": req.To} {
		_, err := svc.store.SystemAccount(ctx, FXAccount, currency)
		if errors.Is(err, ErrAccountNotFound) {
			VEError.Add(field, "unsupported currency")
		} else if err != nil {
			return FXQuote{}, err
		}
	}
	if req.From == req.To {
		VEError.Add("to", "must be a different currency")
	}
	sell, buy := req.SellAmount, req.BuyAmount
	if (sell == 0) == (buy == 0) {
		VEError.Add("sell_amount", "set either sell_amount or buy_amount")
	}
	for field, n := range map[string]int64{"sell_amount": sell, "buy_amount": buy} {
		if n < 0 || n > MaxAmount {
			VEError.Add(field, fmt.Sprintf("must be between 1 and %d", MaxAmount))
		}
	}
	if err := VEError.Err(); err != nil {
		return FXQuote{}, err
	}

	rate, err := svc.fx.Rates.Rate(ctx, req.From, req.To)
	if err != nil {
		return FXQuote{}, fmt.Errorf("rate for %s/%s: %w", req.From, req.To, err)
	}
	// What the customer gets rounds down, and what they pay rounds up: the
	// fraction of a cent in between is never ours to give away.
	if sell > 0 {
		buy, err = fx.Convert(sell, req.From, req.To, rate, fx.Down)
	} else {
		sell, err = fx.Cost(buy, req.From, req.To, rate)
	}
	if err != nil {
		return FXQuote{}, err
	}
	switch {
	case buy == 0:
		VEError.Add("sell_amount", "too small to buy anything")
	case sell > MaxAmount:
		VEError.Add("buy_amount", fmt.Sprintf("would cost more than %d", MaxAmount))
	}
	if err := VEError.Err(); err != nil {
		return FXQuote{}, err
	}
	return svc.store.CreateQuote(ctx, walletdb.CreateQuoteParams{
		ID:           uuid.NewV7(),
		OwnerID:      owner,
		SellCurrency: req.From,
		SellAmount:   sell,
		BuyCurrency:  req.To,
		BuyAmount:    buy,
		Fee:          fx.Fee(sell, svc.fx.FeeBps),
		Rate:         int64(rate),
		TtlSeconds:   svc.fx.QuoteTTL.Seconds(),
	})
}

// CreateQuote stores a quote. It expires TtlSeconds from now, by the
// database's clock, the one LockQuote checks it with.
func (store *Store) CreateQuote(ctx context.Context, p walletdb.CreateQuoteParams) (FXQuote, error) {
	quote, err := store.queries.CreateQuote(ctx, p)
	if err != nil {
		return FXQuote{}, fmt.Errorf("create quote: %w", err)
	}
	return quote, nil
}
