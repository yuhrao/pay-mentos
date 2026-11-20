package wallet

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
)

var ErrInsufficientFunds = apperr.NewRuleError("insufficient_funds", "insufficient funds")

func lockAccounts(ctx context.Context, q *walletdb.Queries, accountIDs ...uuid.UUID) error {
	slices.SortFunc(accountIDs, func(a, b uuid.UUID) int {
		return bytes.Compare(a[:], b[:])
	})

	for _, id := range accountIDs {
		if _, err := q.LockAccount(ctx, id); err != nil {
			return fmt.Errorf("lock account %s: %w", id, err)
		}
	}

	return nil
}

func (s *Store) Transfer(ctx context.Context, from, to uuid.UUID, amount int64, currency string) (Transaction, error) {
	var posted Transaction

	err := s.inTx(ctx, func(q *walletdb.Queries) error {
		lockAccounts(ctx, q, from, to)

		bal, err := q.GetAccountBalance(ctx, from)
		if err != nil {
			return fmt.Errorf("get balance %s: %w", from, err)
		}
		if bal.Balance < amount {
			return fmt.Errorf("wallet %s: %w", from, ErrInsufficientFunds)
		}

		posted, err = insertTransaction(ctx, q, NewTransaction{
			Description: "transfer",
			Postings: []Posting{
				{AccountID: from, Direction: Debit, Amount: amount, Currency: currency},
				{AccountID: to, Direction: Credit, Amount: amount, Currency: currency},
			},
		})
		if err != nil {
			return fmt.Errorf("transfer: %w", err)
		}

		return nil
	})

	return posted, err
}
