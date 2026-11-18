BEGIN;

-- One line of a transaction: an amount debited or credited to an account.
CREATE TABLE IF NOT EXISTS entries (
  id             bigint          GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  transaction_id uuid            NOT NULL REFERENCES transactions (id),
  account_id     uuid            NOT NULL,
  direction      entry_direction NOT NULL,
  amount         bigint          NOT NULL CHECK (amount > 0),
  currency       text            NOT NULL,
  created_at     timestamptz     NOT NULL DEFAULT now(),
  -- an entry's currency must match its account's currency
  FOREIGN KEY (account_id, currency) REFERENCES accounts (id, currency)
);

-- Postgres does not index foreign keys for us.
CREATE INDEX IF NOT EXISTS entries_transaction_id_idx ON entries (transaction_id);

CREATE INDEX IF NOT EXISTS entries_account_id_idx ON entries (account_id);

COMMIT;
