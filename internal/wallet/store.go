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
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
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

// ErrAccountNotFound is returned when an account does not exist. It wraps
// apperr.ErrNotFound, so the HTTP layer answers with a 404.
var ErrAccountNotFound = fmt.Errorf("account %w", apperr.ErrNotFound)

// ErrAccountExists is returned when an account would break a uniqueness rule:
// one wallet per owner and currency, one system account per name and currency.
var ErrAccountExists = fmt.Errorf("%w: account already exists", apperr.ErrConflict)

// Store is the wallet's data access layer, often called a repository. It wraps
// the sqlc queries, and owns database transactions.
type Store struct {
	pool    *pgxpool.Pool
	reports *pgxpool.Pool // long reads: statements, trial balances, reconciliations
	queries *walletdb.Queries
	tx      pgx.Tx
}

// NewStore returns a Store that runs its queries on pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool:    pool,
		reports: pool,
		queries: walletdb.New(pool),
	}
}

// ReportsOn gives the store's long reads a pool of their own: a bulkhead.
// However many of them run at once, payments never wait behind them for a
// connection.
func (store *Store) ReportsOn(pool *pgxpool.Pool) *Store {
	store.reports = pool
	return store
}

func (store *Store) WithTx(tx pgx.Tx) *Store {
	return &Store{
		pool:    store.pool,
		reports: store.reports,
		queries: store.queries.WithTx(tx),
		tx:      tx,
	}
}

func (store *Store) CreateAccount(ctx context.Context, account NewAccount) (Account, error) {
	var acc Account

	err := store.inTx(ctx, func(queries *walletdb.Queries) error {
		var err error
		acc, err = queries.CreateAccount(ctx, account)
		if err != nil || acc.Kind != KindWallet {
			return err
		}
		return enqueue(ctx, queries, walletevents.WalletCreated, acc.ID, eventWallet(acc))
	})

	if isUniqueViolation(err) {
		return Account{}, ErrAccountExists
	}

	if err != nil {
		return Account{}, fmt.Errorf("create account %w", err)
	}

	return acc, nil
}

func (store *Store) SystemAccount(ctx context.Context, name, currency string) (Account, error) {
	acc, err := store.queries.GetSystemAccount(ctx, walletdb.GetSystemAccountParams{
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

func (store *Store) Account(ctx context.Context, id uuid.UUID) (Account, error) {
	acc, err := store.queries.GetAccount(ctx, id)

	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("get account %s: %w", id, err)
	}

	return acc, nil
}

func (store *Store) Balance(ctx context.Context, id uuid.UUID) (AccountBalance, error) {
	balance, err := store.queries.GetAccountBalance(ctx, id)

	if errors.Is(err, pgx.ErrNoRows) {
		return AccountBalance{}, ErrAccountNotFound
	}
	if err != nil {
		return AccountBalance{}, fmt.Errorf("get account balance %s: %w", id, err)
	}

	return balance, nil
}

func (store *Store) Entries(ctx context.Context, id uuid.UUID, before int64, limit int32) ([]Entry, error) {
	if before <= 0 {
		before = math.MaxInt64
	}

	entries, err := store.queries.ListEntriesByAccount(ctx, walletdb.ListEntriesByAccountParams{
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
