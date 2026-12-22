package notification

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yuhrao/paymentos/internal/notification/notificationdb"
)

// Store remembers what we sent, and what we gave up on.
type Store struct {
	pool *pgxpool.Pool
	q    *notificationdb.Queries
}

// NewStore returns a Store on pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool: pool,
		q:    notificationdb.New(pool),
	}
}

func (s *Store) Deliver(ctx context.Context, m Message, send func() error) (bool, error) {
	sent := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := s.q.WithTx(tx).InsertNotification(ctx, notificationdb.InsertNotificationParams{
			EventID:   m.EventID,
			UserID:    m.UserID,
			Recipient: m.To,
			Subject:   m.Subject,
		})
		if err != nil || n == 0 {
			return err
		}

		sent = true

		return send()
	})
	if err != nil {
		return false, fmt.Errorf("deliver: %w", err)
	}

	return sent, nil
}

// DeadLetter is a notification that could not be delivered, kept for a
// person to replay.
type DeadLetter = notificationdb.DeadLetter

func (s *Store) DeadLetter(ctx context.Context, d notificationdb.InsertDeadLetterParams) error {
	if err := s.q.InsertDeadLetter(ctx, d); err != nil {
		return fmt.Errorf("deat letter %s %d: %w", d.Stream, d.Seq, err)
	}

	return nil
}

func (s *Store) DeadLetters(ctx context.Context) ([]DeadLetter, error) {
	return s.q.ListDeadLetters(ctx)
}

func (s *Store) Replayed(ctx context.Context, d DeadLetter) error {
	return s.q.MarkReplayed(ctx, notificationdb.MarkReplayedParams{
		Stream: d.Stream,
		Seq:    d.Seq,
	})
}
