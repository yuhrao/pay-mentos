package outbox

import (
	"context"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
)

type Relay struct {
	pool      *pgxpool.Pool
	js        jetstream.JetStream
	logger    *slog.Logger
	BatchSize int
	MaxWait   time.Duration
}

func NewRelay(pool *pgxpool.Pool, js jetstream.JetStream, logger *slog.Logger) *Relay {
	return &Relay{pool: pool, js: js, logger: logger, BatchSize: 100, MaxWait: 5 * time.Second}
}

type message struct {
	Seq     int64
	EventID uuid.UUID
	Subject string
	Payload []byte
}

func (r *Relay) PublishBatch(ctx context.Context) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("outbox: begin: %w", err)
	}

	defer tx.Rollback(ctx)

	// FOR UPDATE locks the rows until we commit. SKIP LOCKED passes over rows
	// another relay has locked, so several instances share the work, and
	// never publish the same rows at the same time.
	rows, _ := tx.Query(ctx, `
		SELECT seq, event_id, subject, payload FROM outbox
		WHERE published_at IS NULL
		ORDER BY seq
		LIMIT $1
		FOR UPDATE SKIP LOCKED`, r.BatchSize)
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message])
	if err != nil {
		return 0, fmt.Errorf("outbox: read: %w", err)
	}

	var published []int64
	var pubErr error
	for _, m := range batch {
		_, pubErr = r.js.Publish(ctx, m.Subject, m.Payload, jetstream.WithMsgID(m.EventID.String()))
		if pubErr != nil {
			// Stop here, so no event overtakes this one.
			pubErr = fmt.Errorf("outbox: publish %s: %w", m.EventID, pubErr)
			break
		}
		published = append(published, m.Seq)
	}
	if len(published) == 0 {
		return 0, pubErr
	}
	// Mark what made it, even when a later event failed.
	_, err = tx.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE seq = ANY($1)`, published)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return 0, fmt.Errorf("outbox: mark published: %w", err)
	}
	return len(published), pubErr
}
