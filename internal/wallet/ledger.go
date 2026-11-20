package wallet

import (
	"context"
	"fmt"
	"uuid"

	"github.com/yuhrao/paymentos/internal/platform/postgres"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
)

type Posting struct {
	AccountID uuid.UUID
	Direction Direction
	Amount    int64
	Currency  string
}

type NewTransaction struct {
	Description string
	Postings    []Posting
}

type Transaction struct {
	walletdb.Transaction
	Entries []Entry `json:"entries"`
}

func (s *Store) inTx(ctx context.Context, fn func(q *walletdb.Queries) error) error {
	return postgres.Retry(ctx, func() error {
		return s.tryTx(ctx, fn)
	})
}

func (s *Store) tryTx(ctx context.Context, fn func(q *walletdb.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

func (s *Store) PostTransaction(ctx context.Context, nt NewTransaction) (Transaction, error) {
	var posted Transaction

	err := s.inTx(ctx, func(q *walletdb.Queries) error {
		var err error
		posted, err = insertTransaction(ctx, q, nt)

		return err
	})
	if err != nil {
		return Transaction{}, fmt.Errorf("post transaction: %w", err)
	}

	return posted, nil
}

func insertTransaction(ctx context.Context, q *walletdb.Queries, nt NewTransaction) (Transaction, error) {
	journal, err := q.CreateTransaction(ctx, nt.Description)
	if err != nil {
		return Transaction{}, fmt.Errorf("insert transaction: %w", err)
	}

	posted := Transaction{Transaction: journal}

	for _, p := range nt.Postings {
		entry, err := q.CreateEntry(ctx, walletdb.CreateEntryParams{
			TransactionID: journal.ID,
			AccountID:     p.AccountID,
			Direction:     p.Direction,
			Amount:        p.Amount,
			Currency:      p.Currency,
		})
		if err != nil {
			return Transaction{}, fmt.Errorf("insert entry: %w", err)
		}

		posted.Entries = append(posted.Entries, entry)
	}

	return posted, nil
}
