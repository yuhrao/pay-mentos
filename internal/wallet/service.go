// Package wallet keeps user money in a double-entry ledger: deposits,
// transfers and holds, over HTTP for users and Connect RPC for other services.
package wallet

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

// SettlementAccountName names the system account that funds deposits: the
// money we hold at our bank, one account per currency.
const SettlementAccountName = "settlement"

// MaxAmount caps a single deposit or transfer, in minor units: a million
// dollars, or a million euros. It catches typos, and keeps sums far from
// overflowing.
const MaxAmount = 100_000_000

// ErrWalletNotFound is returned when there's no wallet with the given ID.
var ErrWalletNotFound = fmt.Errorf("wallet %w", apperr.ErrNotFound)

// Money is an amount in minor units of a currency, like cents for USD. It's
// an integer, never a float, and it never travels without its currency.
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Service is the wallet's business logic. It validates input, enforces the
// rules, and uses the Store to persist the results. It knows nothing about
// HTTP, so every way into the service gets the same rules.
type Service struct {
	store  *Store
	userID *uuid.UUID
	fx     FX
}

// NewService returns a Service that keeps its data in store.
func NewService(store *Store) *Service {
	return &Service{store: store}
}

func (svc *Service) WithTx(tx pgx.Tx) *Service {
	c := *svc
	c.store = svc.store.WithTx(tx)
	return &c
}

func (svc *Service) AsUser(userID uuid.UUID) *Service {
	c := *svc
	c.userID = &userID

	return &c
}

var _currencyCodeRegex = regexp.MustCompile(`^[A-Z]{3}$`)

func (svc *Service) CreateWallet(ctx context.Context, ownerID, currency string) (Account, error) {
	var VEError apperr.ValidationError

	parsedOwnerID, err := uuid.Parse(ownerID)
	if err != nil {
		VEError.Add("owner_id", "must be a UUID")
	}

	if !_currencyCodeRegex.MatchString(currency) {
		VEError.Add("currency", "must be a three-letter ISO 4217 code, like USD")
	}

	if err := VEError.Err(); err != nil {
		return Account{}, err
	}

	_, err = svc.store.SystemAccount(ctx, SettlementAccountName, currency)

	if errors.Is(err, ErrAccountNotFound) {
		VEError.Add("currency", "unsupported currency")
		return Account{}, VEError.Err()
	}

	if err != nil {
		return Account{}, err
	}

	acc, err := svc.store.CreateAccount(ctx, NewAccount{
		Kind:          KindWallet,
		OwnerID:       &parsedOwnerID,
		Name:          currency + " wallet",
		Currency:      currency,
		NormalBalance: Credit,
	})

	if errors.Is(err, ErrAccountExists) {
		return Account{}, fmt.Errorf("%w, owner already has a wallet in %s", apperr.ErrConflict, currency)
	}

	return acc, err
}

func (svc *Service) Wallet(ctx context.Context, id uuid.UUID) (Account, error) {
	acc, err := svc.store.Account(ctx, id)

	if errors.Is(err, ErrAccountNotFound) || (err == nil && !svc.canReadWallet(acc)) {
		return Account{}, ErrWalletNotFound
	}
	return acc, err
}

func (svc *Service) canReadWallet(acc Account) bool {
	if acc.Kind != KindWallet {
		return false
	}

	// system request: not scoped to any user, may read everything
	if svc.userID == nil {
		return true
	}

	return acc.OwnerID != nil && acc.OwnerID.Compare(*svc.userID) == 0
}

func (svc *Service) Balance(ctx context.Context, id uuid.UUID) (AccountBalance, error) {
	if _, err := svc.Wallet(ctx, id); err != nil {
		return AccountBalance{}, err
	}

	return svc.store.Balance(ctx, id)
}

func (svc *Service) Deposit(ctx context.Context, walletID uuid.UUID, amount Money) (Transaction, error) {
	var VEError apperr.ValidationError

	checkAmount(&VEError, amount.Amount)

	walletAcc, err := svc.Wallet(ctx, walletID)
	if err != nil {
		return Transaction{}, err
	}

	if amount.Currency != walletAcc.Currency {
		VEError.Add("currency", fmt.Sprintf("must match wallet's currency, %s", walletAcc.Currency))
	}

	if err := VEError.Err(); err != nil {
		return Transaction{}, err
	}

	settlementAcc, err := svc.store.SystemAccount(ctx, SettlementAccountName, walletAcc.Currency)
	if err != nil {
		return Transaction{}, fmt.Errorf("settlement account for %s: %v", walletAcc.Currency, err)
	}

	return svc.store.Deposit(ctx, settlementAcc, walletAcc, amount.Amount)
}

func checkAmount(VEError *apperr.ValidationError, amount int64) {
	switch {
	case amount <= 0:
		VEError.Add("amount", "must be a positive number of minor units, like 1050 for 10.50")
	case amount > MaxAmount:
		VEError.Add("amount", fmt.Sprintf("must be at most %d", MaxAmount))
	}
}

// A Transfer is money that moved from one wallet to another.
type Transfer struct {
	TransactionID uuid.UUID
	From, To      uuid.UUID
	Amount        Money
	CreatedAt     time.Time
}

func (svc *Service) Transfer(ctx context.Context, fromID, toID string, amount Money) (Transfer, error) {
	var VEError apperr.ValidationError
	checkAmount(&VEError, amount.Amount)

	from, err := svc.walletFromField(ctx, &VEError, "from", fromID)
	if err != nil {
		return Transfer{}, err
	}

	to, err := (&Service{store: svc.store}).walletFromField(ctx, &VEError, "to", toID)
	if err != nil {
		return Transfer{}, err
	}

	if from.ID != uuid.Nil() && to.ID != uuid.Nil() {
		switch {
		case from.ID == to.ID:
			VEError.Add("to", "must be a different wallet")
		case from.Currency != to.Currency:
			VEError.Add("to", "must be a "+from.Currency+" wallet, like from")
		case amount.Currency != from.Currency:
			VEError.Add("currency", "must match the wallets' currency, "+from.Currency)
		}
	}

	if err := VEError.Err(); err != nil {
		return Transfer{}, err
	}

	tx, err := svc.store.Transfer(ctx, from, to, amount.Amount)
	if err != nil {
		return Transfer{}, err
	}

	return Transfer{
		Amount:        amount,
		TransactionID: tx.ID,
		From:          from.ID,
		To:            to.ID,
		CreatedAt:     tx.CreatedAt,
	}, nil
}

func (svc *Service) walletFromField(ctx context.Context, VEError *apperr.ValidationError, field, id string) (Account, error) {
	wid, err := uuid.Parse(id)
	if err != nil {
		VEError.Add(field, "must be a wallet ID")
		return Account{}, nil
	}
	wallet, err := svc.Wallet(ctx, wid)
	if errors.Is(err, ErrWalletNotFound) {
		VEError.Add(field, "no such wallet")
		return Account{}, nil
	}

	return wallet, err
}

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// EntriesPage is one page of an account's entries, newest first, with a
// cursor to the next page, as long as there is one.
type EntriesPage struct {
	Entries    []Entry
	NextCursor string
}

func (svc *Service) Entries(ctx context.Context, walletID uuid.UUID, cursor string, limit int) (EntriesPage, error) {
	var VEError apperr.ValidationError

	if limit < 1 || limit > MaxPageSize {
		VEError.Add("limit", fmt.Sprintf("muse be between 1 and %d", MaxPageSize))
	}

	before, err := decodeCursor(cursor)
	if err != nil {
		VEError.Add("cursor", "invalid cursor")
	}

	if err := VEError.Err(); err != nil {
		return EntriesPage{}, err
	}

	if _, err := svc.Wallet(ctx, walletID); err != nil {
		return EntriesPage{}, err
	}

	entries, err := svc.store.Entries(ctx, walletID, before, int32(limit+1))
	if err != nil {
		return EntriesPage{}, err
	}

	page := EntriesPage{Entries: entries}

	if len(entries) > limit {
		page.Entries = entries[:limit]
		page.NextCursor = encodeCursor(entries[limit-1].ID)
	}

	return page, nil
}

func encodeCursor(id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(id, 10)))
}

func decodeCursor(cursor string) (int64, error) {
	if cursor == "" {
		return 0, nil
	}

	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, err
	}

	id, err := strconv.ParseInt(string(decoded), 10, 64)

	if err != nil || id <= 0 || encodeCursor(id) != cursor {
		return 0, errors.New("invalid cursor")
	}

	return id, nil
}
