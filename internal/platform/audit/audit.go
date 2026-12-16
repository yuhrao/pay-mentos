// Package audit records sensitive actions: who did what, to what, and from
// where. Rows are only ever added — the app role may INSERT, nothing else.
package audit

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/mtls"
	"go.opentelemetry.io/otel/trace"
)

// An Event is one sensitive action.
type Event struct {
	Actor   string
	Action  string
	Target  string
	Details any
}

// DB is a pool or a transaction: anything that runs a statement.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Record adds e to the audit log in db: the transaction that does the action,
// so the action and its record commit together, or not at all. Where it came
// from is read from ctx: the service that called us, by its certificate, the
// request ID, and the trace.
func Record(ctx context.Context, db DB, e Event) error {
	var traceID string
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		traceID = sc.TraceID().String()
	}
	_, err := db.Exec(ctx, `
	INSERT INTO audit_log
	(actor, action, target, details, client, request_id, trace_id)
	VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		e.Actor, e.Action, e.Target, e.Details, mtls.PeerFrom(ctx), httpx.RequestIDFrom(ctx), traceID)
	if err != nil {
		return fmt.Errorf("audit %s: %w", e.Action, err)
	}
	return nil
}
