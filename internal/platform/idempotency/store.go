package idempotency

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	goredis "github.com/redis/go-redis/v9"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
)

const (
	// How long we remember a key. Most retries come within seconds; a
	// day also covers a phone that was offline overnight
	TTL = 24 * time.Hour
	// How long a claim lasts. A request that holds a key for longer
	// died before it could finish, or let go.
	_lease = time.Minute
)

// Store keeps idempotency keys in Postgres, the source of truth, with an
// optional Redis cache of completed responses in front of it.
type Store struct {
	pool  *pgxpool.Pool
	cache *goredis.Client
}

// NewStore returns a Store that keeps keys in the idempotency_keys table of
// pool's database. cache may be nil.
func NewStore(pool *pgxpool.Pool, cache *goredis.Client) *Store {
	return &Store{pool: pool, cache: cache}
}

func (s *Store) claim(ctx context.Context, key Key) (Response, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Response{}, fmt.Errorf("claim key: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`
		INSERT INTO idempotency_keys (scope, key, fingerprint, expires_at)
		VALUES ($1, $2, $3, now() + $4::interval)
		ON CONFLICT (scope, key) DO NOTHING`,
		key.Scope, key.Value, key.Fingerprint, TTL,
	)
	if err != nil {
		return Response{}, fmt.Errorf("claim key: %w", err)
	}

	if tag.RowsAffected() == 0 {
		// the key exists: lock its row, and look at it
		if resp, err := s.existing(ctx, tx, key); resp.Replayed || err != nil {
			return resp, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Response{}, fmt.Errorf("claim key: %w", err)
	}

	return Response{}, nil
}

// Run runs work once per key. The first request with a key runs work inside a
// database transaction, and stores its response in that same transaction, so
// both commit, or neither does. A retry with the same key and request gets
// the stored response back, and work doesn't run again.
func (s *Store) Run(ctx context.Context, key Key, work func(tx pgx.Tx) (Response, error)) (Response, error) {
	if resp, err := s.cached(ctx, key); resp.Replayed || err != nil {
		return resp, err
	}

	resp, err := s.claim(ctx, key)
	switch {
	case err != nil:
		return Response{}, err
	case resp.Replayed:
		s.remember(ctx, key, resp)
		return resp, nil
	}

	err = postgres.Retry(ctx, func() error {
		var err error
		resp, err = s.attempt(ctx, key, work)
		return err
	})
	if err != nil {
		// the transaction rolled back, so nothing happened. Let go of the key,
		// so the client can fix the request, and send it again with that key.
		s.release(ctx, key)
		return Response{}, err
	}
	s.remember(ctx, key, resp)
	return resp, nil
}

// existing locks the row of a key that's already there, and decides: it
// returns the response to replay, or an error, or neither. Neither means the
// key was abandoned, and this request takes it over.
func (s *Store) existing(ctx context.Context, tx pgx.Tx, key Key) (Response, error) {
	var (
		fingerprint, body []byte
		status            string
		code              *int
		abandoned         bool
	)
	err := tx.QueryRow(ctx, `
		SELECT fingerprint, status, response_code, response_body,
			locked_at < now() - $3::interval
		FROM idempotency_keys
		WHERE scope = $1 AND key = $2
		FOR UPDATE`,
		key.Scope, key.Value, _lease).Scan(&fingerprint, &status, &code, &body, &abandoned)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// a request that failed released the key a moment ago: a retry can claim it
		return Response{}, ErrInProgress
	case err != nil:
		return Response{}, fmt.Errorf("get key: %w", err)
	}

	switch {
	case !bytes.Equal(fingerprint, key.Fingerprint):
		// same key, different request: refuse
		return Response{}, ErrKeyReused
	case status == "completed":
		// replay the stored response, byte for byte
		return Response{Status: *code, Body: body, Replayed: true}, nil
	case !abandoned:
		// another request is running it: the client retries later
		return Response{}, ErrInProgress
	}

	// in progress for longer than the lease: the request that claimed it died
	// before its transaction committed. Take the key over.
	_, err = tx.Exec(ctx, `
		UPDATE idempotency_keys SET locked_at = now()
		WHERE scope = $1 AND key = $2`,
		key.Scope, key.Value)
	if err != nil {
		return Response{}, fmt.Errorf("take over key: %w", err)
	}
	return Response{}, nil
}

// attempt runs work and completes k, in one database transaction: both
// commit, or neither does.
func (s *Store) attempt(ctx context.Context, k Key, work func(tx pgx.Tx) (Response, error)) (Response, error) {
	// Read committed, like the wallet's own transactions: the row locks that
	// work takes rely on it.
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Response{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	resp, err := work(tx)
	if err != nil {
		return Response{}, err
	}

	// Complete the key in the same transaction as the work. The status check
	// proves the key is still ours: if another request completed it first, we
	// roll back, and our work never happened.
	tag, err := tx.Exec(ctx, `
		UPDATE idempotency_keys
		SET status = 'completed', response_code = $3, response_body = $4, completed_at = now()
		WHERE scope = $1 AND key = $2 AND status = 'in_progress'`,
		k.Scope, k.Value, resp.Status, resp.Body)
	if err != nil {
		return Response{}, fmt.Errorf("complete key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return Response{}, ErrInProgress
	}

	if err := tx.Commit(ctx); err != nil {
		return Response{}, fmt.Errorf("commit: %w", err)
	}
	return resp, nil
}

// release deletes k's claim after its work failed, so the key can run again.
func (s *Store) release(ctx context.Context, k Key) {
	// release it even if the client hung up, which cancels ctx.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		DELETE FROM idempotency_keys
		WHERE scope = $1 AND key = $2 AND status = 'in_progress'`,
		k.Scope, k.Value)
	if err != nil {
		// not fatal: the lease runs out, and a retry takes the key over.
		slog.WarnContext(ctx, "release idempotency key", "err", err)
	}
}

// Cleanup deletes expired keys every interval, until ctx is canceled.
func (s *Store) Cleanup(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		tag, err := s.pool.Exec(ctx, `DELETE FROM idempotency_keys WHERE expires_at < now()`)
		if err != nil {
			slog.WarnContext(ctx, "delete expired idempotency keys", "err", err)
			continue
		}
		slog.InfoContext(ctx, "deleted expired idempotency keys", "count", tag.RowsAffected())
	}
}
