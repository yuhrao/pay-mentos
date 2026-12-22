// Package walletevents is the wallet service's event contract:
// every event it publishes, and the WALLET stream they travel on.

package walletevents

import (
	"strings"
	"time"
	"uuid"

	"github.com/nats-io/nats.go/jetstream"
)

// Stream is the NATS JetStream stream every wallet event is published to.
const Stream = "WALLET"

const (
	WalletCreated       = "wallet.wallet.created.v1"
	DepositCompleted    = "wallet.deposit.completed.v1"
	TransferCompleted   = "wallet.transfer.completed.v1"
	ConversionCompleted = "wallet.conversion.completed.v1"
)

// Subject returns the subject an event of type t is published on, like
// wallet.events.wallet.created.v1.
func Subject(t string) string {
	return "wallet.events." + strings.TrimPrefix(t, "wallet.")
}

// StreamConfig returns the stream's configuration, replicated replicas times.
func StreamConfig(replicas int) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:        Stream,
		Description: "Everything that happens to a wallet",
		Subjects:    []string{"wallet.events.>"},
		Storage:     jetstream.FileStorage,
		Replicas:    replicas,
		Retention:   jetstream.LimitsPolicy,
		MaxAge:      30 * 24 * time.Hour,
		MaxBytes:    1 << 30,
		Discard:     jetstream.DiscardOld,
		Duplicates:  10 * time.Minute,
	}
}

// Wallet is the payload of the wallet events: created, frozen and so on.
type Wallet struct {
	ID       uuid.UUID `json:"id"`
	OwnerID  uuid.UUID `json:"owner_id"`
	Currency string    `json:"currency"`
}

// Deposit is the data of a deposit.completed event: money came into a wallet
// from outside.
type Deposit struct {
	TransactionID uuid.UUID `json:"transaction_id"`
	Wallet        Wallet    `json:"wallet"`
	Amount        int64     `json:"amount"`
}

// Transfer is the data of a transfer.completed event: money moved from one
// wallet to another.
type Transfer struct {
	TransactionID uuid.UUID `json:"transaction_id"`
	From          Wallet    `json:"from"`
	To            Wallet    `json:"to"`
	Amount        int64     `json:"amount"`
}

// Conversion is the data of a conversion.completed event: a customer sold one
// currency for another, from one of their wallets to the other.
type Conversion struct {
	TransactionID uuid.UUID `json:"transaction_id"`
	QuoteID       uuid.UUID `json:"quote_id"`
	From          Wallet    `json:"from"`
	To            Wallet    `json:"to"`
	Sold          int64     `json:"sold"`
	Fee           int64     `json:"fee"`
	Bought        int64     `json:"bought"`
	Rate          int64     `json:"rate"`
}
