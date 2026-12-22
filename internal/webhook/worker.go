package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/yuhrao/paymentos/internal/webhook/signature"
	"github.com/yuhrao/paymentos/internal/webhook/webhookdb"
)

// Schedule is how long we wait before each retry: a day and a bit, in all, so
// a receiver that's down overnight still gets everything.
var Schedule = []time.Duration{
	5 * time.Second,
	5 * time.Minute,
	30 * time.Minute,
	2 * time.Hour,
	5 * time.Hour,
	10 * time.Hour,
	10 * time.Hour,
}

var _attempts = promauto.NewCounterVec(
	prometheus.CounterOpts{
		Name: "webhook_attempts_total",
		Help: "Webhook delivery attempts, by what happened next: succeeded, pending or failed",
	},
	[]string{"state"},
)

const _batchSize = 20

// A Worker sends due deliveries, and writes down how each attempt went.
type Worker struct {
	q        *webhookdb.Queries
	client   *http.Client
	logger   *slog.Logger
	Schedule []time.Duration
	wake     chan struct{}
}

// NewWorker returns a Worker that sends with client.
func NewWorker(
	q *webhookdb.Queries,
	client *http.Client,
	logger *slog.Logger,
	Schedule []time.Duration,
	wake chan struct{},
) *Worker {
	return &Worker{
		q:        q,
		client:   client,
		logger:   logger,
		Schedule: Schedule,
		wake:     wake,
	}
}

func (w *Worker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Worker) Run(ctx context.Context) {
	w.logger.Info("webhook worker started", "schedule", w.Schedule)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()

	for {
		n, err := w.DeliverDue(ctx)
		if err != nil && ctx.Err() == nil {
			w.logger.Warn("deliver webhooks", "err", err)
		}
		if n == _batchSize {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-tick.C:
		}
	}
}

func (w *Worker) DeliverDue(ctx context.Context) (int, error) {
	due, err := w.q.ClaimDue(ctx, _batchSize)
	if err != nil {
		return 0, fmt.Errorf("claim deliveries: %w", err)
	}
	ctx = context.WithoutCancel(ctx)
	var wg sync.WaitGroup

	for _, d := range due {
		wg.Go(func() {
			w.deliver(ctx, d)
		})
	}

	wg.Wait()

	return len(due), nil
}

func (w *Worker) deliver(ctx context.Context, d webhookdb.ClaimDueRow) {
	start := time.Now()

	status, err := w.send(ctx, d)

	attempt := webhookdb.RecordAttemptParams{
		ID:             d.ID,
		State:          "succeeded",
		LastStatus:     int32(status),
		LastResponseMs: int32(time.Since(start)),
	}
	log := w.logger.With("delivery", d.ID, "attempt", d.Attempts+1, "status", status)

	if err != nil {
		attempt.LastError = err.Error()
		attempt.State, attempt.RetryInSeconds = w.retry(int(d.Attempts) + 1)
		log.Warn("webhook failed", "ms", attempt.LastResponseMs)
	} else {
		log.Info("webhook delivered", "ms", attempt.LastResponseMs)
	}

	_attempts.WithLabelValues(attempt.State).Inc()

	if err := w.q.RecordAttempt(ctx, attempt); err != nil {
		log.Error("record attempt", "err", err)
	}
}

func (w *Worker) retry(_attempts int) (string, float64) {
	if _attempts > len(w.Schedule) {
		return "failed", 0
	}
	wait := w.Schedule[_attempts-1]
	wait += rand.N(wait/10 + 1)

	return "pending", wait.Round(time.Millisecond).Seconds()
}

func (w *Worker) send(ctx context.Context, d webhookdb.ClaimDueRow) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Url, bytes.NewReader(d.Payload))
	if err != nil {
		return 0, err
	}

	err = signature.Sign(req.Header, d.Secret, d.EventID.String(), time.Now(), d.Payload)
	if err != nil {
		return 0, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "payments-webhooks/1")

	resp, err := w.client.Do(req)
	if err != nil {
		return 0, errors.Unwrap(err)
	}
	defer resp.Body.Close()

	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, fmt.Errorf("receiver answered %s", resp.Status)
	}

	return resp.StatusCode, nil
}
