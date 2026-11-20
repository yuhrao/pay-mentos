package postgres

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

const MaxAttempts = 5

func Retry(ctx context.Context, fn func() error) error {
	backoff := 10 * time.Millisecond
	for attempt := 1; ; attempt++ {

		err := fn()
		if err == nil || !retriable(err) {
			return err
		}
		if attempt == MaxAttempts {
			return fmt.Errorf("gave up after %d attempts: %w", attempt, err)
		}

		select {
		case <-time.After(rand.N(backoff)):
		case <-ctx.Done():
			return err
		}

		backoff *= 2
	}
}

func retriable(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return false
	}
	switch pgErr.Code {
	case "40001", "40P01": // serialization_failure, deadlock_detected
		return true
	}
	return false
}
