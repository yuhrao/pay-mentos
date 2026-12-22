package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var _runs = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "job_runs_total",
	Help: "Runs of scheduled jobs, by job, and whether they succees",
}, []string{"job", "status"})

// A Job is work that runs on a schedule.
type Job struct {
	Name  string
	Every time.Duration
	At    time.Duration
	Run   func(ctx context.Context) (summary any, err error)
}

func (j Job) Next(t time.Time) time.Time {
	return t.Add(-j.At).Truncate(j.Every).Add(j.Every + j.At)
}

// A Runner runs jobs when they're due, and keeps their history in the
// job_runs table, which every service with jobs has.
type Runner struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
	jobs   []Job
}

// NewRunner returns a Runner for jobs, with their history in pool's database.
func NewRunner(pool *pgxpool.Pool, logger *slog.Logger, jobs []Job) *Runner {
	return &Runner{
		pool:   pool,
		logger: logger,
		jobs:   jobs,
	}
}

func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup

	for _, j := range r.jobs {
		wg.Go(func() {
			for {
				slot := j.Next(time.Now())
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Until(slot)):
					r.run(ctx, j, slot)
				}
			}
		})
	}
	wg.Wait()
}

func (r *Runner) run(ctx context.Context, j Job, slot time.Time) {
	var id int64
	err := r.pool.QueryRow(ctx,
		`INSERT INTO job_runs (job, slot) VALUES ($1, $2) ON CONFLICT (job, slot) DO NOTHING RETURNING id`,
		j.Name, slot).
		Scan(&id)

	if errors.Is(err, pgx.ErrNoRows) {
		return
	}

	if err != nil {
		r.logger.ErrorContext(ctx, "claim a job run", "job", j.Name, "err", err)
		return
	}

	runCtx, cancel := context.WithDeadline(ctx, j.Next(slot))

	start := time.Now()
	summary, err := j.Run(runCtx)
	cancel()

	status, took := "succeeded", time.Since(start).Round(time.Millisecond)

	if err != nil {
		status, summary = "failed", map[string]string{"error": err.Error()}
		r.logger.ErrorContext(ctx, "job failed", "job", j.Name, "took", took, "err", err)
	} else {
		r.logger.InfoContext(ctx, "job succeeded", "job", j.Name, "took", took)
	}

	// job_runs.summary is jsonb: whatever the job returned goes out as JSON
	// text, not the value itself — a bare string arrives as text and would
	// be refused
	if raw, marshalErr := json.Marshal(summary); marshalErr == nil {
		summary = string(raw)
	} else {
		r.logger.ErrorContext(ctx, "marshal a job run summary", "job", j.Name, "err", marshalErr)
	}

	_runs.WithLabelValues(j.Name, status).Inc()

	_, err = r.pool.Exec(
		context.WithoutCancel(ctx),
		`UPDATE job_runs SET status = $2, summary = $3, finished_at = now() WHERE id = $1`,
		id, status, summary,
	)
	if err != nil {
		r.logger.ErrorContext(ctx, "record a job run", "job", j.Name, "err", err)
	}
}
