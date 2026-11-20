package postgres_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
)

func TestRetry(t *testing.T) {
	t.Helper()

	newPgErr := func(code string) *pgconn.PgError {
		return &pgconn.PgError{Code: code}
	}

	conflict := newPgErr("40001")
	deadlock := newPgErr("40P01")
	broken := errors.New("connection refused")

	testCases := []struct {
		desc  string
		errs  []error
		calls int
		ok    bool
	}{
		{"works the first time", nil, 1, true},
		{"retries a serialization failure", []error{conflict}, 2, true},
		{"retries a wrapped deadlock", []error{fmt.Errorf("commit: %w", deadlock), deadlock}, 3, true},
		{"gives up eventually", slices.Repeat([]error{conflict}, 10), postgres.MaxAttempts, false},
		{"never retries", []error{broken}, 1, false},
	}
	for _, TC := range testCases {
		t.Run(TC.desc, func(t *testing.T) {
			var calls int
			err := postgres.Retry(t.Context(), func() error {
				calls++
				if calls <= len(TC.errs) {
					return TC.errs[calls-1]
				}
				return nil
			})

			if calls != TC.calls || (err == nil) != TC.ok {
				t.Errorf("%d calls, error %v; want %d calls, ok = %t", calls, err, TC.calls, TC.ok)
			}
		})
	}
}
