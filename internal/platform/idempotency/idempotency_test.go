package idempotency_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
)

// newStore uses the wallet's database: every service's database has the
// idempotency_keys table.
func newStore(t *testing.T) *idempotency.Store {
	t.Helper()

	dsn := os.Getenv("WALLET_TEST_DB_URL")
	if dsn == "" {
		t.Skip("WALLET_TEST_DB_URL not set, skipping integration test")
	}

	pool, err := postgres.NewPool(t.Context(), dsn, 4)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	t.Cleanup(pool.Close)

	return idempotency.NewStore(pool, nil)
}

// newKey returns the key value, sent by caller with a request to move amount.
func newKey(caller, value string, amount int) idempotency.Key {
	// A map of ints always encodes, so there's no error to check.
	fingerprint, _ := idempotency.Fingerprint("POST", "/v1/transfers", map[string]int{"amount": amount})

	return idempotency.Key{Scope: caller, Value: value, Fingerprint: fingerprint}
}

func TestRun(t *testing.T) {
	t.Parallel()
	store := newStore(t)
	alice, bob := uuid.New().String(), uuid.New().String() // two callers, new every run

	// Fake work: runs counts how often work really ran, and each response
	// says which run produced it.
	runs := 0

	created := func(pgx.Tx) (idempotency.Response, error) {
		runs++
		return idempotency.JSON(http.StatusCreated, map[string]int{"run": runs})
	}

	errInvalid := errors.New("invalid input")
	invalid := func(pgx.Tx) (idempotency.Response, error) {
		runs++
		return idempotency.Response{}, errInvalid
	}
	// duplicate sends the same request again while its own work is still
	// running. The duplicate must be refused, and never run.
	duplicate := func(tx pgx.Tx) (idempotency.Response, error) {
		_, err := store.Run(t.Context(), newKey(alice, "running", 500), created)
		if !errors.Is(err, idempotency.ErrInProgress) {
			return idempotency.Response{}, fmt.Errorf("duplicate: got %v, want ErrInProgress", err)
		}

		return created(tx)
	}

	// The rows run in order, and share keys.
	testCases := []struct {
		name     string
		caller   string
		key      string
		amount   int
		work     func(pgx.Tx) (idempotency.Response, error)
		err      error
		body     string
		replayed bool
	}{
		{"runs the first time", alice, "completed", 500, created, nil, `{"run":1}`, false},
		{"replays a retry", alice, "completed", 500, created, nil, `{"run":1}`, true},
		{"refuses a different request", alice, "completed", 900, created, idempotency.ErrKeyReused, "", false},
		{"keys are per caller", bob, "completed", 500, created, nil, `{"run":2}`, false},
		{"a failure", alice, "released", 500, invalid, errInvalid, "", false},
		{"doesn't burn the key", alice, "released", 500, created, nil, `{"run":4}`, false},
		{"refuses a duplicate in progress", alice, "running", 500, duplicate, nil, `{"run":5}`, false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := store.Run(t.Context(), newKey(tc.caller, tc.key, tc.amount), tc.work)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			body := strings.TrimSpace(string(resp.Body))
			if body != tc.body || resp.Replayed != tc.replayed {
				t.Errorf("got %s replayed=%t, want %s replayed=%t", body, resp.Replayed, tc.body, tc.replayed)
			}
		})
	}
}
