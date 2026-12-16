// Package notification tells users what happened to their money.
// It reacts to the events other services publish: nobody calls it.
package notification

import (
	"encoding/json"
	"fmt"
	"uuid"

	"github.com/yuhrao/paymentos/internal/platform/events"
	"github.com/yuhrao/paymentos/internal/transfer/transferevents"
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
)

// A Message is an email to one user, about one event.
type Message struct {
	EventID uuid.UUID
	UserID  uuid.UUID
	To      string
	Subject string
	Body    string
}

// A PermanentError won't go away if we try again, like an event that doesn't
// decode, or a user who doesn't exist. Any other error might.
type PermanentError struct {
	Err error
}

func (e *PermanentError) Error() string {
	return e.Err.Error()
}

func (e *PermanentError) Unwrap() error {
	return e.Err
}

// Permanent marks err as one that retries can't fix.
func Permanent(err error) error {
	return &PermanentError{Err: err}
}

func compose(evt events.Event) (Message, bool, error) {
	m := Message{EventID: evt.ID}

	switch evt.Type {
	case transferevents.Completed, transferevents.Failed:
		var t transferevents.Transfer
		if err := json.Unmarshal(evt.Data, &t); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = t.UserID
		if evt.Type == transferevents.Completed {
			m.Subject = "You sent " + money(t.Amount, t.Currency)
			m.Body = "Your transfer went through. Transfer ID: " + t.ID.String()
		} else {
			m.Subject = "Your transfer of " + money(t.Amount, t.Currency) + "didn't go through"
			m.Body = "Reason: " + t.FailureReason + ". Nothing left your wallet."

		}
	case walletevents.TransferCompleted:
		var t walletevents.Transfer
		if err := json.Unmarshal(evt.Data, &t); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = t.To.OwnerID
		m.Subject = "You received " + money(t.Amount, t.To.Currency)
		m.Body = "It's in your wallet, ready to spend."

	default:
		return m, false, nil
	}
	return m, true, nil
}

func money(amount int64, currency string) string {
	if currency == "JPY" {
		return fmt.Sprintf("%d JPY", amount)
	}
	return fmt.Sprintf("%d.%02d %s", amount/100, amount%100, currency)
}
