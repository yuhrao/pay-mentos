package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/yuhrao/paymentos/internal/notification/notificationdb"
	"github.com/yuhrao/paymentos/internal/platform/logging"
	"github.com/yuhrao/paymentos/internal/platform/natsx"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

var tracer = otel.Tracer("github.com/yuhrao/paymentos/internal/notification")

const ackWait = 30 * time.Second

// deadLetters should stay at zero. When it moves, someone should look.
var deadLetters = promauto.NewCounter(prometheus.CounterOpts{
	Name: "notification_dead_letters_total",
	Help: "Messages we gave up on, and wrote to the dead letters table.",
})

// streamWait is how long we tolerate the streams not existing yet at boot.
const streamWait = 30 * time.Second

func (n *Notifier) Consume(
	ctx context.Context, js jetstream.JetStream, stream string, subjects ...string,
) (jetstream.ConsumeContext, error) {
	var consumer jetstream.Consumer
	var err error
	// The streams are created by the publisher services, which boot alongside
	// us; wait briefly for them instead of failing our own startup.
	deadline := time.Now().Add(streamWait)
	for {
		consumer, err = js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
			Durable:        "notification",
			Description:    "tells users what happened to their money",
			FilterSubjects: subjects,
			DeliverPolicy:  jetstream.DeliverNewPolicy,
			AckPolicy:      jetstream.AckExplicitPolicy,
			AckWait:        ackWait,
			MaxDeliver:     n.MaxAttempts,
			MaxAckPending:  100,
		})
		if err == nil || !errors.Is(err, jetstream.ErrStreamNotFound) || ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		n.logger.Info("stream not up yet, waiting", "stream", stream)
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		return nil, fmt.Errorf("consumer on %s: %w", stream, err)
	}

	n.logger.Info("consuming", "stream", stream, "subjects", subjects)

	return consumer.Consume(n.handle)
}

func (n *Notifier) handle(msg jetstream.Msg) {
	meta, err := msg.Metadata()
	if err != nil {
		n.logger.Error("not a jetstream message", "subject", msg.Subject(), "err", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), ackWait/2)
	defer cancel()
	ctx = logging.With(ctx,
		slog.String("stream", meta.Stream),
		slog.Uint64("seq", meta.Sequence.Stream),
		slog.Uint64("delivery", meta.NumDelivered),
	)
	// The trace goes on from the relay that published it: every delivery is
	// a span of its own, so retries show up in the trace too.
	ctx, span := tracer.Start(telemetry.Extract(ctx, natsx.HeaderCarrier{Header: msg.Headers()}),
		"process "+msg.Subject(), trace.WithSpanKind(trace.SpanKindConsumer))
	defer span.End()

	err = n.process(ctx, msg.Data())
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	var permanentErr *PermanentError

	switch {
	case err == nil:
		_ = msg.Ack()
	case !errors.As(err, &permanentErr) && meta.NumDelivered < uint64(n.MaxAttempts):
		delay := n.backoff(meta.NumDelivered)
		n.logger.WarnContext(ctx, "notification failed, retrying", "in", delay, "err", err)
		_ = msg.NakWithDelay(delay)
	default:
		n.logger.ErrorContext(ctx, "notification failed for good: dead letter", "err", err)
		n.deadletter(ctx, msg, err)
	}
}

func (n *Notifier) deadletter(ctx context.Context, msg jetstream.Msg, cause error) {
	meta, _ := msg.Metadata()
	err := n.store.DeadLetter(ctx, notificationdb.InsertDeadLetterParams{
		Stream:     meta.Stream,
		Seq:        int64(meta.Sequence.Stream),
		Subject:    msg.Subject(),
		Payload:    msg.Data(),
		Error:      cause.Error(),
		Deliveries: int32(meta.NumDelivered),
	})
	if err != nil {
		n.logger.ErrorContext(ctx, "keep dead letter", "err", err)
		_ = msg.Nak()
		return
	}
	deadLetters.Inc()
	// The letter is on disk, so the message is done: without the ack it
	// would haunt the ack-pending window and stall the consumer.
	_ = msg.Ack()
}

func (n *Notifier) backoff(delivery uint64) time.Duration {
	d := min(n.Backoff<<min(delivery-1, 16), time.Minute)
	return (d/2 + rand.N(d/2+1)).Round(time.Millisecond)
}

func (n *Notifier) Replay(ctx context.Context) (int, error) {
	letters, err := n.store.DeadLetters(ctx)
	if err != nil {
		return 0, fmt.Errorf("dead letters: %w", err)
	}
	replayed := 0
	for _, d := range letters {
		ctx := logging.With(ctx,
			slog.String("stream", d.Stream),
			slog.Int64("seq", d.Seq),
		)
		if err := n.process(ctx, d.Payload); err != nil {
			n.logger.WarnContext(ctx, "replay failed, keep it", "err", err)
			continue
		}
		if err := n.store.Replayed(ctx, d); err != nil {
			return replayed, err
		}
		replayed++
	}

	return replayed, nil
}
