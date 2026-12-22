package wallet

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"time"
	"uuid"

	"github.com/yuhrao/paymentos/internal/fx"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
)

// A StatementLine is one entry on a wallet's statement, and the balance after it.
type StatementLine struct {
	PostedAt      time.Time
	TransactionID uuid.UUID
	Description   string
	Amount        int64
	Balance       int64
	Currency      string
}

// StatementHeader names the columns of Record.
var StatementHeader = []string{
	"date", "description", "amount",
	"balance", "currency", "transaction_id",
}

func (l StatementLine) Record() ([]string, error) {
	amount, err := fx.Format(l.Amount, l.Currency)
	if err != nil {
		return nil, err
	}

	balance, err := fx.Format(l.Balance, l.Currency)
	if err != nil {
		return nil, err
	}

	return []string{
			l.PostedAt.UTC().Format(time.RFC3339),
			cell(l.Description),
			amount,
			balance,
			l.Currency,
			l.TransactionID.String(),
		},
		nil
}

func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}

	return s
}

const _statementsPageSize = 500

func (s *Store) Statement(ctx context.Context, acc Account, since, until time.Time) iter.Seq2[StatementLine, error] {
	return func(yield func(StatementLine, error) bool) {
		fail := func(err error) { yield(StatementLine{}, fmt.Errorf("statement: %w", err)) }
		tx, err := s.reports.BeginTx(ctx, _snapshot)
		if err != nil {
			fail(err)
			return
		}

		defer tx.Rollback(ctx)
		q := s.queries.WithTx(tx)

		balance, err := q.BalanceBefore(ctx, walletdb.BalanceBeforeParams{
			AccountID: acc.ID,
			Before:    since,
		})
		if err != nil {
			fail(err)
			return
		}

		page := walletdb.StatementPageParams{
			AccountID: acc.ID,
			AfterAt:   since,
			Until:     until,
			PageSize:  _statementsPageSize,
		}

		for {
			entries, err := q.StatementPage(ctx, page)
			if err != nil {
				fail(err)
				return
			}

			for _, e := range entries {
				amount := e.Amount
				if e.Direction != acc.NormalBalance {
					amount = -amount
				}
				balance += amount
				line := StatementLine{
					PostedAt:      e.CreatedAt,
					TransactionID: e.TransactionID,
					Description:   e.Description,
					Amount:        amount,
					Balance:       balance,
					Currency:      acc.Currency,
				}
				if !yield(line, nil) {
					return
				}
				page.AfterAt, page.AfterID = e.CreatedAt, e.ID // the next page starts after this entry
			}
			if len(entries) < _statementsPageSize {
				return
			}
		}
	}
}

func (s *Service) Statement(ctx context.Context, id uuid.UUID, first, last time.Time) (iter.Seq2[StatementLine, error], error) {
	w, err := s.Wallet(ctx, id)
	if err != nil {
		return nil, err
	}

	return s.store.Statement(ctx, w, first, last.AddDate(0, 0, 1)), nil
}

func (s *Store) TrialBalance(ctx context.Context, before time.Time) ([]walletdb.TrialBalanceRow, error) {
	lines, err := walletdb.New(s.reports).TrialBalance(ctx, before)
	if err != nil {
		return nil, fmt.Errorf("trial balance: %w", err)
	}

	return lines, nil
}

func (s *Service) TrialBalance(ctx context.Context, before time.Time) ([]walletdb.TrialBalanceRow, error) {
	return s.store.TrialBalance(ctx, before)
}
