BEGIN;

CREATE TABLE notifications (
    event_id  uuid        PRIMARY KEY,
    user_id   uuid        NOT NULL,
    recipient text        NOT NULL,
    subject   text        NOT NULL,
    sent_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE dead_letters (
    stream text NOT NULL,
    seq bigint NOT NULL,
    subject text NOT NULL,
    -- exactly as it arrived: it might not even decode
    payload bytea NOT NULL,
    error text NOT NULL,
    deliveries integer NOT NULL,
    failed_at timestamptz NOT NULL DEFAULT now(),
    replayed timestamptz,
    PRIMARY KEY (stream, seq)
);

COMMIT;
