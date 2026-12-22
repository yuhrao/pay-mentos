package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/yuhrao/paymentos/internal/platform/events"
	"github.com/yuhrao/paymentos/internal/platform/natsx"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
	"github.com/yuhrao/paymentos/internal/transfer/transferevents"
	"github.com/yuhrao/paymentos/internal/webhook/webhookdb"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

var (
	_tracer        = otel.Tracer("github.com/yuhrao/paymentos/internal/webhook")
	errUndecodable error
)

// A Payload is what a receiver gets: the event, in an envelope of our own,
// which stays the same whatever changes inside our system.
type Payload struct {
	ID        uuid.UUID       `json:"id"`
	Type      string          `json:"type"`
	CreatedAt time.Time       `json:"created_at"`
	Data      json.RawMessage `json:"data"`
}

// FanOut turns transfer events into deliveries, one for each endpoint that
// wants them. It's a durable consumer, like the notification service's.
type FanOut struct {
	q      *webhookdb.Queries
	wake   func()
	logger *slog.Logger
}

// NewFanOut returns a FanOut that wakes the worker when there's work.
func NewFanOut(q *webhookdb.Queries, wake func(), logger *slog.Logger) *FanOut {
	return &FanOut{
		q:      q,
		wake:   wake,
		logger: logger,
	}
}

// Consume starts the durable consumer on the TRANSFER stream.
func (f *FanOut) Consume(ctx context.Context, js jetstream.JetStream) (jetstream.ConsumeContext, error) {
	// The transfer service creates the TRANSFER stream, and in Kubernetes they
	// may start in any order: wait for it instead of failing our own startup.
	if err := natsx.WaitForStream(ctx, js, transferevents.Stream); err != nil {
		return nil, err
	}
	consumer, err := js.CreateOrUpdateConsumer(ctx, transferevents.Stream, jetstream.ConsumerConfig{
		Durable:        "webhook",
		Description:    "turns transfer events into webhook deliveries",
		FilterSubjects: []string{"transfer.events.>"},
		DeliverPolicy:  jetstream.DeliverNewPolicy,
		AckPolicy:      jetstream.AckExplicitPolicy,
		AckWait:        30 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("consumer on %s: %w", transferevents.Stream, err)
	}
	return consumer.Consume(f.handle)
}

// handle runs for each event; the fan-out itself is the next bit.
func (f *FanOut) handle(msg jetstream.Msg) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ctx, span := _tracer.Start(telemetry.Extract(
		ctx,
		natsx.HeaderCarrier{Header: msg.Headers()}),
		"fan out "+msg.Subject(),
		trace.WithSpanKind(trace.SpanKindConsumer))
	defer span.End()

	n, err := f.fanOut(ctx, msg.Data())

	switch {
	case errors.Is(err, errUndecodable):
		f.logger.ErrorContext(ctx, "dropping event", "subject", msg.Subject(), "err", err)
		msg.Term()
	case err != nil:
		f.logger.WarnContext(ctx, "fan out failed, retrying", "err", err)
		msg.NakWithDelay(5 * time.Second)
	default:
		if n > 0 {
			f.wake()
		}
		msg.Ack()
	}
}

func (f *FanOut) fanOut(ctx context.Context, b []byte) (int64, error) {
	var evt events.Event
	var t transferevents.Transfer
	if err := json.Unmarshal(b, &evt); err != nil {
		return 0, fmt.Errorf("%w: %w", errUndecodable, err)
	}
	if err := json.Unmarshal(evt.Data, &t); err != nil {
		return 0, fmt.Errorf("%w: %s: %w", errUndecodable, evt.Type, err)
	}

	payload, err := json.Marshal(Payload{ID: evt.ID, Type: evt.Type, CreatedAt: evt.OccurredAt, Data: evt.Data})
	if err != nil {
		return 0, err
	}

	return f.q.FanOut(ctx, webhookdb.FanOutParams{
		EventID:   evt.ID,
		EventType: evt.Type,
		Payload:   payload,
		UserID:    t.UserID,
	})
}
