package outbox

import (
	"log/slog"
	"time"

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
