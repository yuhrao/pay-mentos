package transfer

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/yuhrao/paymentos/internal/platform/telemetry"
	"github.com/yuhrao/paymentos/internal/transfer/risk"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

var _saga = map[State]struct {
	name           string
	run            func(Wallet, context.Context, Transfer) error
	next, rejected State
}{
	Pending:      {"hold", Wallet.Hold, FundsHeld, Failed},
	InReview:     {"in_review", timedOut, "", Compensating},
	FundsHeld:    {"capture", Wallet.Capture, Completed, Compensating},
	Compensating: {"release", Wallet.Release, Reversed, ""},
}

// An Orchestrator drives transfers through the saga, one step at a time.
// Any number can run: claims and versions keep them out of each other's way.
type Orchestrator struct {
	store        *Store
	wallet       Wallet
	screener     Screener
	logger       *slog.Logger
	wake         chan struct{}
	BatchSize    int
	Lease        time.Duration
	PollInterval time.Duration
	Backoff      time.Duration
}

// NewOrchestrator returns an Orchestrator with sensible defaults.
func NewOrchestrator(store *Store, wallet Wallet, screener Screener, logger *slog.Logger) *Orchestrator {
	return &Orchestrator{
		store:        store,
		wallet:       wallet,
		screener:     screener,
		logger:       logger,
		wake:         make(chan struct{}, 1),
		BatchSize:    10,
		Lease:        10 * time.Second,
		PollInterval: time.Second,
		Backoff:      time.Second,
	}
}

func (o *Orchestrator) Wake() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *Orchestrator) Run(ctx context.Context) {
	o.logger.Info("orchestrator started", "lease", o.Lease)
	for ctx.Err() == nil {
		n, err := o.RunOnce(ctx)
		if err != nil && ctx == nil {
			o.logger.Warn("claim transfers", "err", err)
		}
		if n > 0 {
			continue
		}
		select {
		case <-ctx.Done():
		case <-o.wake:
		case <-time.After(o.PollInterval):
		}
	}
}

func (o *Orchestrator) RunOnce(ctx context.Context) (int, error) {
	batch, err := o.store.Claim(ctx, o.BatchSize, o.Lease)
	if err != nil {
		return 0, err
	}

	var wg sync.WaitGroup
	for _, t := range batch {
		wg.Go(func() {
			o.step(context.WithoutCancel(ctx), t)
		})
	}

	wg.Wait()

	return len(batch), nil
}

func (o *Orchestrator) step(ctx context.Context, t Transfer) {
	s := _saga[t.State]
	ctx, span := _tracer.Start(telemetry.Extract(ctx, t.traceContext), "saga "+s.name,
		trace.WithAttributes(attribute.String("transfer.id", t.ID.String())))
	defer span.End()
	log := o.logger.With("transfer", t.ID, "step", s.name)

	next, err := o.screen(ctx, t, s.next)
	if err == nil {
		err = s.run(o.wallet, ctx, t)
	}

	var rejection *Rejection
	switch {
	case err == nil:
		t, err = o.store.Advance(ctx, t, next, Step{Name: s.name, Outcome: "succeeded"})
		if err == nil {
			log.InfoContext(ctx, "step succeeded", "state", t.State)
			finished(t)
		}
	case errors.As(err, &rejection) && s.rejected != "":
		t.FailureReason = rejection.Reason
		t, err = o.store.Advance(ctx, t, s.rejected, Step{Name: s.name, Outcome: "rejected", Detail: rejection.Reason})
		if err != nil {
			log.WarnContext(ctx, "step rejected", "reason", t.FailureReason, "state", t.State)
		} else {
			finished(t)
		}
	default:
		delay := o.backoff(t.attempts)
		log.WarnContext(ctx, "step failed, retrying", "attempt", t.attempts+1, "in", delay, "err", err)
		span.SetStatus(codes.Error, err.Error())
		_stepRetries.WithLabelValues(s.name).Inc()
		err = o.store.Retry(ctx, t, Step{Name: s.name, Outcome: "failed", Detail: err.Error()}, time.Now().Add(delay))
	}
	if errors.Is(err, ErrStale) {
		log.InfoContext(ctx, "transfer moved on without us")
	} else if err != nil {
		log.ErrorContext(ctx, "record step", "err", err)
	}
}

func (o *Orchestrator) backoff(attempts int32) time.Duration {
	d := min(o.Backoff<<min(attempts, 16), time.Minute)
	return (d/2 + rand.N(d/2+1)).Round(time.Millisecond)
}

func (o *Orchestrator) screen(ctx context.Context, t Transfer, next State) (State, error) {
	if t.State != Pending {
		return next, nil
	}
	a, err := o.screener.Screen(ctx, t)
	if err != nil {
		return "", err
	}

	if err := o.store.Decide(ctx, t.ID, a); err != nil {
		return "", err
	}

	_riskDecisions.WithLabelValues(a.Decision.String()).Inc()

	switch a.Decision {
	case risk.Deny:
		return "", &Rejection{Reason: "risk_declined"}
	case risk.Review:
		return InReview, nil
	}

	return next, nil
}

func timedOut(Wallet, context.Context, Transfer) error {
	return &Rejection{Reason: "review_timed_out"}
}
