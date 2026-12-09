package wallet

import (
	"context"
	"encoding/json"
	"fmt"
	"uuid"

	"github.com/yuhrao/paymentos/internal/platform/events"
	"github.com/yuhrao/paymentos/internal/platform/telemetry"
	"github.com/yuhrao/paymentos/internal/wallet/walletdb"
	"github.com/yuhrao/paymentos/internal/wallet/walletevents"
)

func enqueue(ctx context.Context, q *walletdb.Queries, typ string, aggregateID uuid.UUID, data any) error {
	evt, err := events.New(typ, aggregateID, data)
	if err != nil {
		return err
	}

	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encode event %s: %w", typ, err)
	}
	err = q.InsertOutboxEvent(ctx, walletdb.InsertOutboxEventParams{
		EventID:      evt.ID,
		Subject:      walletevents.Subject(typ),
		Payload:      payload,
		TraceContext: telemetry.Carry(ctx),
	})
	if err != nil {
		return fmt.Errorf("enqueue event %s: %w", typ, err)
	}

	return nil
}

func eventWallet(acc Account) walletevents.Wallet {
	w := walletevents.Wallet{
		ID:       acc.ID,
		Currency: acc.Currency,
	}

	if acc.OwnerID != nil {
		w.OwnerID = *acc.OwnerID
	}

	return w
}
