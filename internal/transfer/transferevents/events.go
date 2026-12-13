// Package transferevents is the transfer service's event contract:
// every event it publishes, and the TRANSFER stream they travel on.

package transferevents

import (
	"strings"
	"time"
	"uuid"

	"github.com/nats-io/nats.go/jetstream"
)

const Stream = "TRANSFER"

const (
	Completed      = "transfer.completed.v1"
	Failed         = "transfer.failed.v1"
	ReviewRequired = "transfer.review_required.v1"
)

func Subject(t string) string {
	return "transfer.events." + strings.TrimPrefix(t, "transfer.")
}

func StreamConfig(replicas int) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:        Stream,
		Description: "Everything that happens to a transfer",
		Subjects:    []string{"transfer.events.>"},
		Storage:     jetstream.FileStorage,
		Replicas:    replicas,
		Retention:   jetstream.LimitsPolicy,
		MaxAge:      30 * 24 * time.Hour,
		MaxBytes:    1 << 30,
		Duplicates:  10 * time.Minute,
	}
}

type Transfer struct {
	ID            uuid.UUID `json:"id"`
	UserID        uuid.UUID `json:"user_id"`
	FromWalletID  uuid.UUID `json:"from_wallet_id"`
	ToWalletID    uuid.UUID `json:"to_wallet_id"`
	Amount        int64     `json:"amount"`
	Currency      string    `json:"currency"`
	State         string    `json:"state"`
	FailureReason string    `json:"failure_reason,omitempty"`
}
