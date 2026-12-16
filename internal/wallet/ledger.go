package wallet

import (
	"context"
	"fmt"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
)

// Posting is one line of a transaction: money in or out of one account.
type Posting struct {
	AccountID uuid.UUID
	Direction Direction
	Amount    int64
	Currency  string
}

// NewTransaction is a transaction we want to record.
type NewTransaction struct {
	Description string
	Postings    []Posting
}

// Transaction is a posted journal entry, together with its entries.
type Transaction struct {
	walletdb.Transaction
	Entries []Entry `json:"entries"`
}

func (store *Store) inTx(ctx context.Context, fn func(queries *walletdb.Queries) error) error {
	if store.tx != nil {
		return fn(store.queries)
	}

	return postgres.Retry(ctx, func() error {
		return store.tryTx(ctx, fn)
	})
}

func (store *Store) tryTx(ctx context.Context, fn func(queries *walletdb.Queries) error) error {
	tx, err := store.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := fn(store.queries.WithTx(tx)); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

func (store *Store) PostTransaction(ctx context.Context, newTx NewTransaction) (Transaction, error) {
	var posted Transaction

	err := store.inTx(ctx, func(queries *walletdb.Queries) error {
		var err error
		posted, err = insertTransaction(ctx, queries, newTx)

		return err
	})
	if err != nil {
		return Transaction{}, fmt.Errorf("post transaction: %w", err)
	}

	return posted, nil
}

func (store *Store) Deposit(ctx context.Context, settlelment, w Account, amount int64) (Transaction, error) {
	var posted Transaction

	err := store.inTx(ctx, func(queries *walletdb.Queries) error {
		var err error

		posted, err = insertTransaction(ctx, queries, NewTransaction{
			Description: "deposit",
			Postings: []Posting{
				{AccountID: settlelment.ID, Direction: Debit, Amount: amount, Currency: w.Currency},
				{AccountID: w.ID, Direction: Credit, Amount: amount, Currency: w.Currency},
			},
		})
		if err != nil {
			return err
		}

		return enqueue(ctx, queries, walletevents.DepositCompleted, w.ID, walletevents.Deposit{
			TransactionID: posted.ID,
			Wallet:        eventWallet(w),
			Amount:        amount,
		})
	})
	if err != nil {
		return Transaction{}, fmt.Errorf("deposit: %w", err)
	}

	return posted, nil
}

func insertTransaction(ctx context.Context, queries *walletdb.Queries, newTx NewTransaction) (Transaction, error) {
	journal, err := queries.CreateTransaction(ctx, newTx.Description)
	if err != nil {
		return Transaction{}, fmt.Errorf("insert transaction: %w", err)
	}

	posted := Transaction{Transaction: journal}

	for _, posting := range newTx.Postings {
		entry, err := queries.CreateEntry(ctx, walletdb.CreateEntryParams{
			TransactionID: journal.ID,
			AccountID:     posting.AccountID,
			Direction:     posting.Direction,
			Amount:        posting.Amount,
			Currency:      posting.Currency,
		})
		if err != nil {
			return Transaction{}, fmt.Errorf("insert entry: %w", err)
		}

		posted.Entries = append(posted.Entries, entry)
	}

	return posted, nil
}
