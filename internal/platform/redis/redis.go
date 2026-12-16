// Package redis is our cache client, with the options we always want.

package redis

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// NewClient returns a client for the Redis server at url, like
// redis://localhost:6379/0. It connects lazily, and reconnects by itself, so a
// Redis that's down now is used again as soon as it's back.
func NewClient(url string) (*goredis.Client, error) {
	opts, err := goredis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("redis: parse url: %w", err)
	}
	opts.DialTimeout = 500 * time.Millisecond
	opts.ReadTimeout = 200 * time.Millisecond
	opts.WriteTimeout = 200 * time.Millisecond
	opts.DialerRetries = 1
	opts.MaxRetries = 1
	goredis.SetLogger(logger{})

	return goredis.NewClient(opts), nil
}

type logger struct{}

func (logger) Printf(ctx context.Context, format string, v ...any) {
	slog.DebugContext(ctx, fmt.Sprintf(format, v...), "component", "go-redis")
}
