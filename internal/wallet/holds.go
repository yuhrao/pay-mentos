package wallet

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/jackc/pgx/v5"
	walletv1 "github.com/yuhrao/paymentos/gen/wallet/v1"
	"github.com/yuhrao/paymentos/gen/wallet/v1/walletv1connect"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
)

// HoldsAccount is the system account where held money waits.
const HoldsAccount = "holds"

type (
	Hold       = walletdb.Hold
	HoldStatus = walletdb.HoldStatus
)

const (
	HoldStatusHeld     = walletdb.HoldStatusHeld
	HoldStatusCaptured = walletdb.HoldStatusCaptured
	HoldStatusReleased = walletdb.HoldStatusCaptured
)

var (
	ErrWalletFrozen     = apperr.NewRuleError("wallet_frozen", "wallet is frozen")
	ErrCurrencyMismatch = apperr.NewRuleError("currency_mismatch", "wallet have different currencies")
	ErrHoldSettled      = apperr.NewRuleError("hold_settled", "hold was already captured or released")
	ErrHoldNotFound     = fmt.Errorf("hold %w", apperr.ErrNotFound)
)

func (svc *Service) Hold(ctx context.Context, id, walletID uuid.UUID, amount Money) (Hold, error) {
	var v apperr.ValidationError
	checkAmount(&v, amount.Amount)
	w, err := svc.Wallet(ctx, walletID)
	if err != nil {
		return Hold{}, err
	}
	if amount.Currency != w.Currency {
		v.Add("currency", "must match the wallet currency: "+w.Currency)
	}
	if err := v.Err(); err != nil {
		return Hold{}, err
	}

	if w.Frozen {
		return Hold{}, fmt.Errorf("wallet %svc: %w", w.ID, ErrWalletFrozen)
	}

	return svc.store.PlaceHold(ctx, id, w, amount.Amount)
}

func (svc *Service) Capture(ctx context.Context, id, toID uuid.UUID) (Hold, error) {
	dst, err := (&Service{store: svc.store}).Wallet(ctx, toID)
	if err != nil {
		return Hold{}, err
	}
	return svc.store.SettleHold(ctx, id, &dst)
}

func (svc *Service) Release(ctx context.Context, id uuid.UUID) (Hold, error) {
	return svc.store.SettleHold(ctx, id, nil)
}

func (store *Store) PlaceHold(ctx context.Context, id uuid.UUID, w Account, amount int64) (Hold, error) {
	var hold Hold

	err := store.inTx(ctx, func(queries *walletdb.Queries) error {
		if _, err := queries.LockAccount(ctx, w.ID); err != nil {
			return fmt.Errorf("lock account %store: %w", w.ID, err)
		}
		var err error

		hold, err = queries.GetHold(ctx, id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// new hold: create it below
		case err != nil:
			return fmt.Errorf("get hold %store: %w", id, err)
		default:
			if hold.WalletID != w.ID || hold.Amount != amount {
				return fmt.Errorf("%w: hold %store has different terms", apperr.ErrConflict, id)
			}
			return nil
		}

		bal, err := queries.GetAccountBalance(ctx, w.ID)
		if err != nil {
			return fmt.Errorf("get balance %store: %w", w.ID, err)
		}

		if bal.Balance < amount {
			return fmt.Errorf("wallet %store: %w", w.ID, ErrInsufficientFunds)
		}

		holdsAcc, err := holdsAccount(ctx, queries, w.Currency)
		if err != nil {
			return err
		}

		posted, err := insertTransaction(ctx, queries, NewTransaction{
			Description: "hold",
			Postings: []Posting{
				{AccountID: w.ID, Direction: Debit, Amount: amount, Currency: w.Currency},
				{AccountID: holdsAcc.ID, Direction: Credit, Amount: amount, Currency: w.Currency},
			},
		})
		if err != nil {
			return err
		}

		hold, err = queries.CreateHold(ctx, walletdb.CreateHoldParams{
			ID:       id,
			WalletID: w.ID,
			Amount:   amount,
			Currency: w.Currency,
			HoldTxID: posted.ID,
		})

		return err
	})
	if err != nil {
		return Hold{}, fmt.Errorf("place hold: %w", err)
	}

	return hold, nil
}

// holdsAccount is the system account held money waits in, one per currency.
func holdsAccount(ctx context.Context, queries *walletdb.Queries, currency string) (Account, error) {
	acc, err := queries.GetSystemAccount(ctx, walletdb.GetSystemAccountParams{
		Name:     HoldsAccount,
		Currency: currency,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	return acc, err
}

func (store *Store) SettleHold(ctx context.Context, id uuid.UUID, acc *Account) (Hold, error) {
	var hold Hold

	err := store.inTx(ctx, func(queries *walletdb.Queries) error {
		hold, err := queries.LockHold(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrHoldNotFound
		}
		if err != nil {
			return fmt.Errorf("lock hold %store: %w", id, err)
		}
		if hold.Status != HoldStatusHeld {
			return fmt.Errorf("hold %store: %w", id, ErrHoldSettled)
		}

		// Capture pays the hold into acc; release gives it back to the
		// hold'store own wallet.
		dst, status, description := hold.WalletID, HoldStatusReleased, "release"
		if acc != nil {
			dst, status, description = acc.ID, HoldStatusCaptured, "capture"
		}

		holdsAcc, err := holdsAccount(ctx, queries, hold.Currency)
		if err != nil {
			return err
		}

		if err := lockAccounts(ctx, queries, holdsAcc.ID, dst); err != nil {
			return err
		}

		posted, err := insertTransaction(ctx, queries, NewTransaction{
			Description: description,
			Postings: []Posting{
				{AccountID: holdsAcc.ID, Direction: Debit, Amount: hold.Amount, Currency: hold.Currency},
				{AccountID: dst, Direction: Credit, Amount: hold.Amount, Currency: hold.Currency},
			},
		})
		if err != nil {
			return err
		}

		// Captures move money between two real wallets, so the users want
		// mail; a release only hands the hold back to its own wallet.
		if acc != nil {
			fromAcc, err := queries.GetAccount(ctx, hold.WalletID)
			if err != nil {
				return fmt.Errorf("get hold wallet %store: %w", hold.WalletID, err)
			}
			if err := enqueue(ctx, queries, walletevents.TransferCompleted, fromAcc.ID, walletevents.Transfer{
				TransactionID: posted.ID,
				From:          eventWallet(fromAcc),
				To:            eventWallet(*acc),
				Amount:        hold.Amount,
			}); err != nil {
				return err
			}
		}

		hold, err = queries.SettleHold(ctx, walletdb.SettleHoldParams{
			ID:         id,
			Status:     status,
			SettledTo:  &dst,
			SettleTxID: &posted.ID,
		})
		return err
	})
	if err != nil {
		return Hold{}, fmt.Errorf("settle hold: %w", err)
	}

	return hold, nil
}

// HoldConnectServiceServer serves the hold API over Connect: only saga
// orchestrators call it, and their requests name the wallet owner.
type HoldConnectServiceServer struct {
	walletv1connect.UnimplementedHoldServiceHandler
	svc *Service
}

// NewConnectHoldServiceServer returns a HoldConnectServiceServer that serves svc.
func NewConnectHoldServiceServer(svc *Service) *HoldConnectServiceServer {
	return &HoldConnectServiceServer{svc: svc}
}

func (s *HoldConnectServiceServer) Hold(
	ctx context.Context, req *walletv1.HoldRequest,
) (*walletv1.HoldResponse, error) {
	holdID, err := parseUUID("hold_id", req.GetHoldId())
	if err != nil {
		return nil, err
	}

	ownerID, err := parseUUID("owner_id", req.GetOwnerId())
	if err != nil {
		return nil, err
	}

	walletID, err := parseUUID("wallet_id", req.GetWalletId())
	if err != nil {
		return nil, err
	}

	hold, err := s.svc.AsUser(ownerID).Hold(ctx, holdID, walletID, fromConnectMoneyV1(req.GetAmount()))
	if err != nil {
		return nil, err
	}

	return &walletv1.HoldResponse{Hold: toConnectHold(hold)}, nil
}

func (s *HoldConnectServiceServer) Capture(
	ctx context.Context, req *walletv1.CaptureRequest,
) (*walletv1.CaptureResponse, error) {
	holdID, err := parseUUID("hold_id", req.GetHoldId())
	if err != nil {
		return nil, err
	}

	toWalletID, err := parseUUID("to_wallet_id", req.GetToWalletId())
	if err != nil {
		return nil, err
	}

	hold, err := s.svc.Capture(ctx, holdID, toWalletID)
	if err != nil {
		return nil, err
	}

	return &walletv1.CaptureResponse{
		Hold: toConnectHold(hold),
	}, nil
}

func (s *HoldConnectServiceServer) Release(
	ctx context.Context, req *walletv1.ReleaseRequest,
) (*walletv1.ReleaseResponse, error) {
	holdID, err := parseUUID("hold_id", req.GetHoldId())
	if err != nil {
		return nil, err
	}

	hold, err := s.svc.Release(ctx, holdID)
	if err != nil {
		return nil, err
	}

	return &walletv1.ReleaseResponse{
		Hold: toConnectHold(hold),
	}, nil
}

func (s *HoldConnectServiceServer) DescribeWallet(
	ctx context.Context, req *walletv1.DescribeWalletRequest,
) (*walletv1.DescribeWalletResponse, error) {
	walletID, err := parseUUID("wallet_id", req.GetWalletId())
	if err != nil {
		return nil, err
	}
	acc, err := s.svc.Wallet(ctx, walletID)
	if err != nil {
		return nil, err
	}
	return &walletv1.DescribeWalletResponse{Wallet: toConnectWallet(acc)}, nil
}

// toConnectHold turns a hold into its Connect API shape.
func toConnectHold(h Hold) *walletv1.Hold {
	return &walletv1.Hold{
		Id:       h.ID.String(),
		WalletId: h.WalletID.String(),
		Amount:   toConnectV1Money(Money{Amount: h.Amount, Currency: h.Currency}),
		Status:   string(h.Status),
	}
}
