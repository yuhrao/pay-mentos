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

	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

const SettlementAccountName = "settlement"

const MaxAmount = 100_000_000

var ErrWalletNowFound = fmt.Errorf("wallet %w", apperr.ErrNotFound)

type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type Service struct {
	store *Store
}

func NewService(store *Store) *Service {
	return &Service{store}
}

var currencyCodeRegex = regexp.MustCompile(`^[A-Z]{3}$`)

func (s *Service) CreateWallet(ctx context.Context, ownerID, currency string) (Account, error) {
	var vErr apperr.ValidationError

	parsedOwnerID, err := uuid.Parse(ownerID)
	if err != nil {
		vErr.Add("owner_id", "must be a UUID")
	}

	if !currencyCodeRegex.MatchString(currency) {
		vErr.Add("currency", "must be a three-letter ISO 4217 code, like USD")
	}

	if err := vErr.Err(); err != nil {
		return Account{}, err
	}

	_, err = s.store.SystemAccount(ctx, SettlementAccountName, currency)

	if errors.Is(err, ErrAccountNotFound) {
		vErr.Add("currency", "unsupported currency")
		return Account{}, vErr.Err()
	}

	if err != nil {
		return Account{}, err
	}

	acc, err := s.store.CreateAccount(ctx, NewAccount{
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

func (s *Service) Wallet(ctx context.Context, id uuid.UUID) (Account, error) {
	acc, err := s.store.Account(ctx, id)

	if errors.Is(err, ErrAccountNotFound) || (err == nil && acc.Kind != KindWallet) {
		return Account{}, ErrWalletNowFound
	}
	return acc, err
}

func (s *Service) Balance(ctx context.Context, id uuid.UUID) (AccountBalance, error) {
	if _, err := s.Wallet(ctx, id); err != nil {
		return AccountBalance{}, err
	}

	return s.store.Balance(ctx, id)
}

func (s *Service) Deposit(ctx context.Context, walletID uuid.UUID, amount Money) (Transaction, error) {
	var vErr apperr.ValidationError

	checkAmount(&vErr, amount.Amount)

	walletAcc, err := s.Wallet(ctx, walletID)
	if err != nil {
		return Transaction{}, err
	}

	if amount.Currency != walletAcc.Currency {
		vErr.Add("currency", fmt.Sprintf("must match wallet's currency, %s", walletAcc.Currency))
	}

	if err := vErr.Err(); err != nil {
		return Transaction{}, err
	}

	settlelmentAcc, err := s.store.SystemAccount(ctx, SettlementAccountName, walletAcc.Currency)
	if err != nil {
		return Transaction{}, fmt.Errorf("settlement account for %s: %v", walletAcc.Currency, err)
	}

	return s.store.PostTransaction(ctx, NewTransaction{
		Description: "deposit",
		Postings: []Posting{
			{
				AccountID: walletAcc.ID,
				Direction: Credit,
				Amount:    amount.Amount,
				Currency:  walletAcc.Currency,
			},
			{
				AccountID: settlelmentAcc.ID,
				Direction: Debit,
				Amount:    amount.Amount,
				Currency:  settlelmentAcc.Currency,
			},
		},
	})
}

func checkAmount(vErr *apperr.ValidationError, amount int64) {
	switch {
	case amount <= 0:
		vErr.Add("amount", "must be a positive number of minor units, like 1050 for 10.50")
	case amount > MaxAmount:
		vErr.Add("amount", fmt.Sprintf("must be at most %d", MaxAmount))
	}
}

type Transfer struct {
	TransactionID uuid.UUID
	From, To      uuid.UUID
	Amount        Money
	CreatedAt     time.Time
}

func (s *Service) Transfer(ctx context.Context, fromID, toID string, amount Money) (Transfer, error) {
	var vErr apperr.ValidationError
	checkAmount(&vErr, amount.Amount)

	from, err := s.walletField(ctx, &vErr, "from", fromID)
	if err != nil {
		return Transfer{}, err
	}

	to, err := s.walletField(ctx, &vErr, "to", toID)
	if err != nil {
		return Transfer{}, err
	}

	if from.ID != uuid.Nil() && to.ID != uuid.Nil() {
		switch {
		case from.ID == to.ID:
			vErr.Add("to", "must be a different wallet")
		case from.Currency != to.Currency:
			vErr.Add("to", "must be a "+from.Currency+" wallet, like from")
		case amount.Currency != from.Currency:
			vErr.Add("currency", "must match the wallets' currency, "+from.Currency)
		}
	}

	if err := vErr.Err(); err != nil {
		return Transfer{}, err
	}

	tx, err := s.store.Transfer(ctx, from.ID, to.ID, amount.Amount, amount.Currency)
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

func (s *Service) walletField(ctx context.Context, vErr *apperr.ValidationError, field, id string) (Account, error) {
	wid, err := uuid.Parse(id)
	if err != nil {
		vErr.Add(field, "must be a wallet ID")
		return Account{}, nil
	}
	w, err := s.Wallet(ctx, wid)
	if errors.Is(err, ErrWalletNowFound) {
		vErr.Add(field, "no such wallet")
		return Account{}, nil
	}

	return w, err
}

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

type EntriePage struct {
	Entries    []Entry
	NextCursor string
}

func (s *Service) Entries(ctx context.Context, walletID uuid.UUID, cursor string, limit int) (EntriePage, error) {
	var vErr apperr.ValidationError

	if limit < 1 || limit > MaxPageSize {
		vErr.Add("limit", fmt.Sprintf("muse be between 1 and %d", MaxPageSize))
	}

	before, err := decodeCursor(cursor)
	if err != nil {
		vErr.Add("cursor", "invalid cursor")
	}

	if err := vErr.Err(); err != nil {
		return EntriePage{}, err
	}

	if _, err := s.Wallet(ctx, walletID); err != nil {
		return EntriePage{}, err
	}

	entries, err := s.store.Entries(ctx, walletID, before, int32(limit+1))
	if err != nil {
		return EntriePage{}, err
	}

	page := EntriePage{Entries: entries}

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

	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, err
	}

	return strconv.ParseInt(string(b), 10, 64)
}
