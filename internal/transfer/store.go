package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yuhrao/paymentos/internal/platform/events"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
	"github.com/yuhrao/paymentos/internal/transfer/transferdb"
	"github.com/yuhrao/paymentos/internal/transfer/transferevents"
)

// Store keeps transfers and their step history.
type Store struct {
	pool *pgxpool.Pool
	q    *transferdb.Queries
}

// NewStore returns a Store on pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool: pool,
		q:    transferdb.New(pool),
	}
}

// Create stores a pending transfer once per idempotency key: a retry with
// the same key returns the first transfer instead.
func (s *Store) Create(ctx context.Context, newTransfer NewTransfer) (transfer Transfer, created bool, err error) {
	row, err := s.q.CreateTransfer(ctx, newTransfer)
	if err == nil {
		return fromRow(row), true, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, false, fmt.Errorf("create transfer: %w", err)
	}

	row, err = s.q.GetTransferByKey(ctx, transferdb.GetTransferByKeyParams{
		UserID:         newTransfer.UserID,
		IdempotencyKey: newTransfer.IdempotencyKey,
	})
	if err != nil {
		return Transfer{}, false, fmt.Errorf("get transfer by key: %w", err)
	}

	return fromRow(row), true, nil
}

// Get returns the transfer with the given ID.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (Transfer, error) {
	row, err := s.q.GetTransfer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, ErrTransferNotFound
	}
	if err != nil {
		return Transfer{}, fmt.Errorf("get transfer %s: %w", id, err)
	}

	return fromRow(row), nil
}

// Claim leases up to n due transfers to the caller, until lease runs out.
func (s *Store) Claim(ctx context.Context, n int, lease time.Duration) ([]Transfer, error) {
	rows, err := s.q.ClaimTransfers(ctx, transferdb.ClaimTransfersParams{
		LeaseUntil: time.Now().Add(lease),
		BatchSize:  int32(n),
	})
	if err != nil {
		return nil, fmt.Errorf("claim transfers: %w", err)
	}

	claimed := make([]Transfer, len(rows))

	for i, row := range rows {
		claimed[i] = fromRow(row)
	}

	return claimed, nil
}

// A Step is one try of a saga step, for the history.
type Step struct {
	Name    string // hold, capture or release
	Outcome string // succeeded, rejected or failed
	Detail  string // why it was rejected, or the error
}

// Advance moves t to next, with its step in the history, and an event when
// the saga is over, in one transaction. If t changed since we read it:
// ErrStale.
func (s *Store) Advance(ctx context.Context, t Transfer, next State, step Step) (Transfer, error) {
	if !t.State.CanBecome(next) {
		return Transfer{}, fmt.Errorf("transfer %s: %s can't become %s", t.ID, t.State, next)
	}

	var moved Transfer
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := q.AdvanceTransfer(ctx, transferdb.AdvanceTransferParams{
			NextState:     string(next),
			ID:            t.ID,
			State:         string(t.State),
			Version:       t.version,
			FailureReason: t.FailureReason,
		})

		if errors.Is(err, pgx.ErrNoRows) {
			return ErrStale
		}

		if err != nil {
			return err
		}
		moved = fromRow(row)
		if err := insertStep(ctx, q, t.ID, step); err != nil {
			return err
		}
		return enqueue(ctx, q, moved)
	})
	if err != nil {
		return Transfer{}, fmt.Errorf("advance transfer %s: %w", t.ID, err)
	}

	return moved, nil
}

// Retry records a failed step, and schedules another try at retryAt: ErrStale
// if the transfer moved on without us.
func (s *Store) Retry(ctx context.Context, t Transfer, step Step, retryAt time.Time) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.RetryTransfer(ctx, transferdb.RetryTransferParams{
			RetryAt: retryAt,
			ID:      t.ID,
			Version: t.version,
		})
		if err != nil {
			return err
		}

		if n == 0 {
			return ErrStale
		}

		return insertStep(ctx, q, t.ID, step)
	})
	if err != nil {
		return fmt.Errorf("retry transfer %s: %w", t.ID, err)
	}

	return nil
}

// insertStep records one try of a saga step.
func insertStep(ctx context.Context, q *transferdb.Queries, transferID uuid.UUID, step Step) error {
	return q.InsertStep(ctx, transferdb.InsertStepParams{
		TransferID: transferID,
		Step:       step.Name,
		Outcome:    step.Outcome,
		Detail:     step.Detail,
	})
}

// enqueue writes t's event to the outbox: when its saga is over. The other
// states have none.
func enqueue(ctx context.Context, q *transferdb.Queries, t Transfer) error {
	typ := transferevents.Failed
	switch t.State {
	case Completed:
		typ = transferevents.Completed
	case Failed, Reversed:
	default:
		return nil
	}
	evt, err := events.New(typ, t.ID, transferevents.Transfer{
		ID:            t.ID,
		UserID:        t.UserID,
		FromWalletID:  t.From,
		ToWalletID:    t.To,
		Amount:        t.Amount,
		Currency:      t.Currency,
		State:         string(t.State),
		FailureReason: t.FailureReason,
	})
	if err != nil {
		return err
	}

	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encode event %s: %w", typ, err)
	}

	return q.InsertOutboxEvent(ctx, transferdb.InsertOutboxEventParams{
		EventID:      evt.ID,
		Subject:      transferevents.Subject(typ),
		Payload:      payload,
		TraceContext: telemetry.Carry(ctx),
	})
}
