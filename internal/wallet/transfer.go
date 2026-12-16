package wallet

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
)

// ErrInsufficientFunds is returned when a transfer would take a wallet below
// zero. Clients get a 422, with the code insufficient_funds.
var ErrInsufficientFunds = apperr.NewRuleError("insufficient_funds", "insufficient funds")

func lockAccounts(ctx context.Context, queries *walletdb.Queries, accountIDs ...uuid.UUID) error {
	slices.SortFunc(accountIDs, func(left, right uuid.UUID) int {
		return bytes.Compare(left[:], right[:])
	})

	for _, id := range accountIDs {
		if _, err := queries.LockAccount(ctx, id); err != nil {
			return fmt.Errorf("lock account %s: %w", id, err)
		}
	}

	return nil
}

func (store *Store) Transfer(ctx context.Context, src, dst Account, amount int64) (Transaction, error) {
	from, to, currency := src.ID, dst.ID, src.Currency

	var posted Transaction

	err := store.inTx(ctx, func(queries *walletdb.Queries) error {
		if err := lockAccounts(ctx, queries, from, to); err != nil {
			return err
		}

		bal, err := queries.GetAccountBalance(ctx, from)
		if err != nil {
			return fmt.Errorf("get balance %s: %w", from, err)
		}
		if bal.Balance < amount {
			return fmt.Errorf("wallet %s: %w", from, ErrInsufficientFunds)
		}

		posted, err = insertTransaction(ctx, queries, NewTransaction{
			Description: "transfer",
			Postings: []Posting{
				{AccountID: from, Direction: Debit, Amount: amount, Currency: currency},
				{AccountID: to, Direction: Credit, Amount: amount, Currency: currency},
			},
		})
		if err != nil {
			return err
		}

		return enqueue(ctx, queries, walletevents.TransferCompleted, from, walletevents.Transfer{
			TransactionID: posted.ID,
			From:          eventWallet(src),
			To:            eventWallet(dst),
			Amount:        amount,
		})
	})
	if err != nil {
		return Transaction{}, fmt.Errorf("transfer: %w", err)
	}

	return posted, err
}
