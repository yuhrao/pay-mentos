package wallet_test

import (
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"uuid"

	"github.com/yuhrao/paymentos/internal/wallet"
)

func usd(cents int64) wallet.Money {
	return wallet.Money{Amount: cents, Currency: "USD"}
}

func newWallet(t *testing.T, svc *wallet.Service, amount int64) uuid.UUID {
	t.Helper()
	w, err := svc.CreateWallet(t.Context(), uuid.NewV4().String(), "USD")
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	if amount > 0 {
		if _, err := svc.Deposit(t.Context(), w.ID, usd(amount)); err != nil {
			t.Fatalf("deposit: %v", err)
		}
	}

	return w.ID
}

func concurrently(n int, fn func() error) []error {
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = fn()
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
	s := newStore(t)
	svc := wallet.NewService(s)
	alice, bob := newWallet(t, svc, 1000), newWallet(t, svc, 0)

	errs := concurrently(10, func() error {
		_, err := svc.Transfer(t.Context(), alice.String(), bob.String(), usd(500))
		return err
	})
	if okCount, _ := tally(t, errs); okCount != 2 {
		t.Errorf("%d transfers succeeded, want 2", okCount)
	}

	if got := balance(t, s, alice); got != 0 {
		t.Errorf("alice's balance = %d, want 0", got)
	}
}

func TestConcurrentTransfersConserveMoney(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	svc := wallet.NewService(s)

	var initialMoney int64 = 10_000

	wallets := make([]uuid.UUID, 4)
	for i := range wallets {
		wallets[i] = newWallet(t, svc, initialMoney)
	}

	errs := concurrently(200, func() error {
		i, j := rand.IntN(4), rand.IntN(3)
		if j >= i {
			j++ // any wallet but i
		}

		amount := usd(rand.Int64N(5000) + 1)

		_, err := svc.Transfer(t.Context(), wallets[i].String(), wallets[j].String(), amount)

		return err
	})

	ok, refused := tally(t, errs)

	t.Logf("%d transfers went through, %d refused for insufficient funds", ok, refused)

	var total int64
	for _, w := range wallets {
		b := balance(t, s, w)
		if b < 0 {
			t.Errorf("wallet %d has a negative balance: %d", w, b)
		}
		total += b
	}

	if total != 4*initialMoney {
		t.Errorf("total = %d, want %d", total, 4*initialMoney)
	}
}
