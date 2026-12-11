package wallet_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
	"github.com/yuhrao/paymentos/internal/wallet"
)

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	if testing.Short() {
		t.Skip("integration test")
	}

	pool, err := postgres.NewPool(t.Context(), postgresURL, 4)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	t.Cleanup(pool.Close)
	// Whatever the test did, the books must balance when it's over.
	t.Cleanup(func() { checkBooks(t, pool) })

	return pool
}

func newStore(t *testing.T) *wallet.Store {
	t.Helper()

	return wallet.NewStore(newPool(t))
}

// When Creating a new account, opens a fresh USD account, so every test works on its own data
func newAccount(t *testing.T, store *wallet.Store, name string, side wallet.Direction) uuid.UUID {
	t.Helper()

	ownerID := uuid.New()

	acc, err := store.CreateAccount(t.Context(), wallet.NewAccount{
		Kind:          wallet.KindWallet,
		Name:          name,
		OwnerID:       &ownerID,
		Currency:      "USD",
		NormalBalance: side,
	})
	if err != nil {
		t.Fatalf("create account %s: %v", name, err)
	}

	return acc.ID
}

func balance(t *testing.T, store *wallet.Store, id uuid.UUID) int64 {
	t.Helper()
	bal, err := store.Balance(t.Context(), id)
	if err != nil {
		t.Fatalf("balance: %v", err)
	}

	return bal.Balance
}

func TestPostTransaction(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	bank := newAccount(t, store, "bank", wallet.Debit)
	alice := newAccount(t, store, "alice", wallet.Credit)

	tx, err := store.PostTransaction(t.Context(), wallet.NewTransaction{
		Description: "alice deposits $50",
		Postings: []wallet.Posting{
			{AccountID: bank, Direction: wallet.Debit, Amount: 5000, Currency: "USD"},
			{AccountID: alice, Direction: wallet.Credit, Amount: 5000, Currency: "USD"},
		},
	})
	if err != nil {
		t.Fatalf("post transaction: %v", err)
	}

	if got := balance(t, store, bank); got != 5000 {
		t.Errorf("blank balance = %d, want 5000", got)
	}

	if got := balance(t, store, alice); got != 5000 {
		t.Errorf("alice balance = %d, want 5000", got)
	}

	entries, err := store.Entries(t.Context(), alice, 0, 10)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if len(entries) != 1 || entries[0].TransactionID != tx.ID {
		t.Errorf("alice has %d entries, want 1 in transaction %s", len(entries), tx.ID)
	}
}

func TestPostTransactionRejectsUnbalanced(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	bob := newAccount(t, store, "bob", wallet.Debit)
	alice := newAccount(t, store, "alice", wallet.Credit)

	_, err := store.PostTransaction(t.Context(), wallet.NewTransaction{
		Description: "alice pays bob $20",
		Postings: []wallet.Posting{
			{AccountID: bob, Direction: wallet.Debit, Amount: 1500, Currency: "USD"},
			{AccountID: alice, Direction: wallet.Credit, Amount: 2000, Currency: "USD"},
		},
	})

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("got error %v, want a check_violation (23514) from postgres", err)
	}
	t.Logf("rejected by Postgres: %s", pgErr.Message)

	if got := balance(t, store, alice); got != 0 {
		t.Errorf("alice balance = %d, want 0", got)
	}

	if got := balance(t, store, bob); got != 0 {
		t.Errorf("bob balance = %d, want 0", got)
	}
}

func TestAccountNotFound(t *testing.T) {
	t.Parallel()
	store := newStore(t)

	_, err := store.Account(t.Context(), uuid.New())

	if !errors.Is(err, wallet.ErrAccountNotFound) {
		t.Fatalf("got error %v, want ErrAccountNotFound", err)
	}
}
