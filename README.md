# pay-mentos

A production-ready payments system, written in Go.

The wallet service keeps a double-entry ledger and answers balance and
deposit questions. Money moves only through the transfer service, which
guards every move with idempotency keys, runs fraud and risk checks and
currency conversion, and settles each move with a saga before events fan out
to the notification and outbound-webhook services. An API gateway is the
public front door, and the auth service issues tokens with user roles.

Services talk to each other over Connect RPC and exchange events through NATS
JetStream. Each service owns its Postgres schema, accessed with sqlc and
pgx, and ships with JSON logs, OpenTelemetry traces and metrics, mTLS
between internals, append-only rules on sensitive tables, and small
read-only containers.
