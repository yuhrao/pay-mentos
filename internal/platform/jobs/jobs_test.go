package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yuhrao/paymentos/internal/platform/jobs"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
)

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	if testing.Short() {
		t.Skip("integration test")
	}

	pool, err := postgres.NewPool(t.Context(), postgresURL, 4)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	t.Cleanup(pool.Close)

	return pool
}

func TestNext(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		every time.Duration
		at    time.Duration
		now   time.Time
		want  time.Time
	}{
		{
			"the slot lands At past the boundary",
			time.Hour, 5 * time.Minute,
			time.Date(2026, 2, 9, 10, 37, 12, 0, time.UTC),
			time.Date(2026, 2, 9, 11, 5, 0, 0, time.UTC),
		},
		{
			"a boundary itself belongs to the next slot",
			200 * time.Millisecond, 0,
			time.Date(2026, 2, 9, 10, 0, 0, 300_000_000, time.UTC),
			time.Date(2026, 2, 9, 10, 0, 0, 400_000_000, time.UTC),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			j := jobs.Job{Name: "test", Every: tt.every, At: tt.at}
			if got := j.Next(tt.now); !got.Equal(tt.want) {
				t.Errorf("Next() = %s, want %s", got, tt.want)
			}
		})
	}
}

// The runner claims a fresh slot in job_runs, runs the job, and the run
// ends up recorded as it went.
func TestRunsJobsAndRecordsThem(t *testing.T) {
	t.Parallel()
	pool := newPool(t)

	done := make(chan string, 2)
	runner := jobs.NewRunner(pool, slog.New(slog.DiscardHandler), []jobs.Job{
		{
			Name:  "test_succeeds",
			Every: 200 * time.Millisecond,
			Run: func(context.Context) (any, error) {
				done <- "succeeded"
				return "screened 2", nil
			},
		},
		{
			Name:  "test_fails",
			Every: 200 * time.Millisecond,
			Run: func(context.Context) (any, error) {
				done <- "failed"
				return nil, errors.New("boom")
			},
		},
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go runner.Run(ctx)

	for range 2 {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatal("the jobs never ran")
		}
	}

	status, summary := recordedRun(t, pool, "test_succeeds")
	if status != "succeeded" || summary != "screened 2" {
		t.Errorf("test_succeeds recorded as %s, summary %v; want succeeded, \"screened 2\"", status, summary)
	}

	status, summary = recordedRun(t, pool, "test_fails")
	if status != "failed" {
		t.Errorf("test_fails recorded as %s, want failed", status)
	} else if got := summary.(map[string]any)["error"]; got != "boom" {
		t.Errorf("test_fails summary %v, want the error boom", summary)
	}
}

// A replica that wrongly thinks it leads claims nothing: every slot it
// reaches is already claimed, so its job never runs.
func TestSkipsSlotsAnotherReplicaClaimed(t *testing.T) {
	t.Parallel()
	pool := newPool(t)

	const every = 200 * time.Millisecond
	ran := make(chan struct{}, 1)
	runner := jobs.NewRunner(pool, slog.New(slog.DiscardHandler), []jobs.Job{
		{
			Name:  "test_claimed",
			Every: every,
			Run: func(context.Context) (any, error) {
				ran <- struct{}{}
				return nil, nil
			},
		},
	})

	// Another replica claims every slot this one could reach in the test.
	now := time.Now()
	for i := range 20 {
		slot := now.Truncate(every).Add(time.Duration(i+1) * every)
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO job_runs (job, slot) VALUES ($1, $2)`, "test_claimed", slot); err != nil {
			t.Fatalf("claim the slots: %v", err)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go runner.Run(ctx)

	select {
	case <-ran:
		t.Error("the job ran a slot another replica had claimed")
	case <-time.After(500 * time.Millisecond):
	}
}

// recordedRun waits until the job's first finished run shows up in
// job_runs, and returns how it went.
func recordedRun(t *testing.T, pool *pgxpool.Pool, job string) (status string, summary any) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		err := pool.QueryRow(t.Context(),
			`SELECT status, summary FROM job_runs WHERE job = $1`, job).
			Scan(&status, &summary)
		if err == nil && status != "running" {
			return status, summary
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("no finished run of %s in job_runs", job)
	return "", nil
}
