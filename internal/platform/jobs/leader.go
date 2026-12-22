package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var _leading = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "jobs_leader",
	Help: "1 while this replica leads, and run the jobs. Summed over replicas: 1.",
})

// An Elector picks one leader among a service's replicas: the one whose
// database session holds an advisory lock. When that session ends, for any
// reason, Postgres releases the lock, and the next replica in line leads.
type Elector struct {
	dsn    string
	lock   string
	Retry  time.Duration
	logger *slog.Logger
}

// NewElector returns an Elector for the lock called name, in the database at dsn.
func NewElector(dsn, lock string, logger *slog.Logger) *Elector {
	return &Elector{
		dsn:    dsn,
		lock:   lock,
		Retry:  5 * time.Second,
		logger: logger,
	}
}

func (e *Elector) Run(ctx context.Context, lead func(ctx context.Context)) {
	for ctx.Err() == nil {
		if err := e.campaign(ctx, lead); err != nil && ctx.Err() == nil {
			e.logger.Warn("lead election", "lock", e.lock, "err", err)
		}

		select {
		case <-ctx.Done():
		case <-time.After(e.Retry):
		}
	}
}

func (e *Elector) campaign(ctx context.Context, lead func(ctx context.Context)) error {
	conn, err := pgx.Connect(ctx, e.dsn)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	e.logger.Info("waiting to lead", "lock", e.lock)

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext($1))`, e.lock); err != nil {
		return err
	}

	e.logger.Info("leading", "lock", e.lock)
	_leading.Set(1)
	defer _leading.Set(0)

	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup

	wg.Go(func() { lead(ctx) })

	defer wg.Wait()
	defer cancel()

	for {
		select {
		case <-ctx.Done():
			e.logger.Info("stepping down", "lock", e.lock)
		case <-time.After(e.Retry):
		}

		if err := ping(ctx, conn, e.Retry); err != nil {
			return fmt.Errorf("lost the session, and the lock: %w", err)
		}
	}
}

func ping(ctx context.Context, conn *pgx.Conn, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return conn.Ping(ctx)
}
