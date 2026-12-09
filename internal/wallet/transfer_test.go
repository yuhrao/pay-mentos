package wallet_test

import (
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"uuid"

	"github.com/yuhrao/paymentos/internal/platform/apperr"
	"github.com/yuhrao/paymentos/internal/wallet"
)

func usd(cents int64) wallet.Money {
	return wallet.Money{Amount: cents, Currency: "USD"}
}

func newWallet(t *testing.T, svc *wallet.Service, amount int64) uuid.UUID {
	t.Helper()
	account, err := svc.CreateWallet(t.Context(), uuid.NewV4().String(), "USD")
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	if amount > 0 {
		if _, err := svc.Deposit(t.Context(), account.ID, usd(amount)); err != nil {
			t.Fatalf("deposit: %v", err)
		}
	}

	return account.ID
}

func concurrently(count int, fn func() error) []error {
	errs := make([]error, count)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for index := range count {
		wg.Go(func() {
			<-start
			errs[index] = fn()
		})
	}
	close(start) // the starting gun: every goroutine is waiting on it
	wg.Wait()
	return errs
}

func tally(t *testing.T, errs []error) (okCount, refusedCount int) {
	t.Helper()
	var failed []error
	for _, err := range errs {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, wallet.ErrInsufficientFunds):
			refusedCount++
		default:
			failed = append(failed, err)
		}
	}

	if len(failed) > 0 {
		t.Errorf("%d of %d transfers failed, the first with: %v", len(failed), len(errs), failed[0])
	}

	return okCount, refusedCount
}

func TestTransferCannotOverdraw(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	svc := wallet.NewService(store)
	alice, bob := newWallet(t, svc, 1000), newWallet(t, svc, 0)

	errs := concurrently(10, func() error {
		_, err := svc.Transfer(t.Context(), alice.String(), bob.String(), usd(500))
		return err
	})
	if okCount, _ := tally(t, errs); okCount != 2 {
		t.Errorf("%d transfers succeeded, want 2", okCount)
	}

	if got := balance(t, store, alice); got != 0 {
		t.Errorf("alice's balance = %d, want 0", got)
	}
}

func TestConcurrentTransfersConserveMoney(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	svc := wallet.NewService(store)

	var initialMoney int64 = 10_000

	wallets := make([]uuid.UUID, 4)
	for index := range wallets {
		wallets[index] = newWallet(t, svc, initialMoney)
	}

	errs := concurrently(200, func() error {
		sender, recipient := rand.IntN(4), rand.IntN(3)
		if recipient >= sender {
			recipient++ // any wallet but the sender
		}

		amount := usd(rand.Int64N(5000) + 1)

		_, err := svc.Transfer(t.Context(), wallets[sender].String(), wallets[recipient].String(), amount)

		return err
	})

	ok, refused := tally(t, errs)

	t.Logf("%d transfers went through, %d refused for insufficient funds", ok, refused)

	var total int64
	for _, walletID := range wallets {
		bal := balance(t, store, walletID)
		if bal < 0 {
			t.Errorf("wallet %d has a negative balance: %d", walletID, bal)
		}
		total += bal
	}

	if total != 4*initialMoney {
		t.Errorf("total = %d, want %d", total, 4*initialMoney)
	}
}

func TestHoldIsIdempotent(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	svc := wallet.NewService(store)
	w := newWallet(t, svc, 1000)

	id := uuid.NewV4()
	hold, err := svc.Hold(t.Context(), id, w, usd(500))
	if err != nil {
		t.Fatalf("hold: %v", err) // a fresh hold must place, not conflict
	}

	// Retrying with the same terms is a no-op, not another debit.
	again, err := svc.Hold(t.Context(), id, w, usd(500))
	if err != nil {
		t.Fatalf("hold retry: %v", err)
	}
	if again.ID != hold.ID {
		t.Errorf("hold retry returned %s, want %s", again.ID, hold.ID)
	}
	if got := balance(t, store, w); got != 500 {
		t.Errorf("balance = %d, want 500", got)
	}

	// The same hold ID with different terms is a conflict.
	if _, err := svc.Hold(t.Context(), id, w, usd(600)); !errors.Is(err, apperr.ErrConflict) {
		t.Errorf("different terms: got %v, want conflict", err)
	}
	if got := balance(t, store, w); got != 500 {
		t.Errorf("balance after conflict = %d, want 500", got)
	}
}
