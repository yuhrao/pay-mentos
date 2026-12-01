BEGIN;

-- Money set aside for a transfer saga, until it's captured or released.
CREATE TYPE hold_status AS ENUM ('held', 'captured', 'released');

CREATE TABLE holds (
    -- chosen by the caller: the idempotency key
    id           uuid        PRIMARY KEY,
    wallet_id    uuid        NOT NULL REFERENCES accounts (id),
    amount       bigint      NOT NULL CHECK (amount > 0),
    currency     text        NOT NULL,
    status       hold_status NOT NULL DEFAULT 'held',
    hold_tx_id   uuid        NOT NULL REFERENCES transactions (id),
    -- where the money went in the end
    settled_to   uuid        REFERENCES accounts (id),
    settle_tx_id uuid        REFERENCES transactions (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    settled_at   timestamptz,
    CHECK ((status = 'held') = (settle_tx_id IS NULL))
);

-- Held money waits in a system account, one per currency.
INSERT INTO
  accounts (kind, name, normal_balance, currency)
VALUES
  ('system', 'holds', 'credit', 'EUR'),
  ('system', 'holds', 'credit', 'GBP'),
  ('system', 'holds', 'credit', 'JPY'),
  ('system', 'holds', 'credit', 'USD')
ON CONFLICT (name, currency)
WHERE
  kind = 'system' DO NOTHING;

-- A frozen wallet can't send or receive money.
ALTER TABLE accounts ADD COLUMN frozen boolean NOT NULL DEFAULT false;

COMMIT;
