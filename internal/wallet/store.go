package wallet

import (
	"context"
	"errors"
	"fmt"
	"math"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
)

type (
	Account        = walletdb.Account
	AccountBalance = walletdb.AccountBalance
	Entry          = walletdb.Entry
	NewAccount     = walletdb.CreateAccountParams
	Direction      = walletdb.EntryDirection
	Kind           = walletdb.AccountKind
)

const (
	Debit  = walletdb.EntryDirectionDebit
	Credit = walletdb.EntryDirectionCredit

	KindWallet = walletdb.AccountKindWallet
	KindSystem = walletdb.AccountKindSystem
)

// Errors
var ErrAccountNotFound = fmt.Errorf("account %w", apperr.ErrNotFound)

var ErrAccountExists = fmt.Errorf("%w: account already exists", apperr.ErrConflict)

type Store struct {
	pool *pgxpool.Pool
	q    *walletdb.Queries
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool: pool,
		q:    walletdb.New(pool),
	}
}

func (s *Store) CreateAccount(ctx context.Context, a NewAccount) (Account, error) {
	acc, err := s.q.CreateAccount(ctx, a)

	if isUniqueViolation(err) {
		return Account{}, ErrAccountExists
	}

	if err != nil {
		return Account{}, fmt.Errorf("create account %w", err)
	}

	return acc, nil
}

func (s *Store) SystemAccount(ctx context.Context, name, currency string) (Account, error) {
	acc, err := s.q.GetSystemAccount(ctx, walletdb.GetSystemAccountParams{
		Name:     name,
		Currency: currency,
	})

	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("get account %s %s: %w", name, currency, err)
	}

	return acc, nil
}

func (s *Store) Account(ctx context.Context, id uuid.UUID) (Account, error) {
	acc, err := s.q.GetAccount(ctx, id)

	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("get account %s: %w", id, err)
	}

	return acc, nil
}

func (s *Store) Balance(ctx context.Context, id uuid.UUID) (AccountBalance, error) {
	b, err := s.q.GetAccountBalance(ctx, id)

	if errors.Is(err, pgx.ErrNoRows) {
		return AccountBalance{}, ErrAccountNotFound
	}
	if err != nil {
		return AccountBalance{}, fmt.Errorf("get account balance %s: %w", id, err)
	}

	return b, nil
}

func (s *Store) Entries(ctx context.Context, id uuid.UUID, before int64, limit int32) ([]Entry, error) {
	if before <= 0 {
		before = math.MaxInt64
	}

	entries, err := s.q.ListEntriesByAccount(ctx, walletdb.ListEntriesByAccountParams{
		AccountID: id,
		BeforeID:  before,
		PageSize:  limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list entries %s: %w", id, err)
	}

	return entries, nil
}

func isUniqueViolation(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "23505" // unique_violation
}
