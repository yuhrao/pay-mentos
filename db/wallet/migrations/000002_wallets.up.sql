BEGIN;

CREATE TYPE account_kind AS ENUM ('wallet', 'system');

COMMENT ON TYPE account_kind IS
  'Scope of an account: wallet = user-owned balance account, system = internal ledger account (e.g. settlement); system accounts have owner_id NULL.';

ALTER TABLE accounts
ADD COLUMN kind account_kind NOT NULL DEFAULT 'wallet';

COMMENT ON COLUMN accounts.kind IS
  'wallet (user-owned, owner_id set) or system (internal, owner_id NULL); backfilled from owner_id, default dropped after migration.';

UPDATE accounts
set
  kind = 'system'
WHERE
  owner_id IS NULL;

ALTER TABLE accounts
ALTER COLUMN kind
DROP DEFAULT;

ALTER TABLE accounts
ADD CONSTRAINT accounts_kind_owner_check CHECK ((kind = 'wallet') = (owner_id IS NOT NULL));

-- Enforce the two identity invariants: one wallet per (owner, currency), one system account per (name, currency).
CREATE UNIQUE INDEX accounts_wallet_owner_currency_idx ON accounts (owner_id, currency)
WHERE
  kind = 'wallet';
CREATE UNIQUE INDEX accounts_system_name_currency_idx ON accounts (name, currency)
WHERE
  kind = 'system';

INSERT INTO
  accounts (kind, name, normal_balance, currency)
VALUES
  ('system', 'settlement', 'debit', 'EUR'),
  ('system', 'settlement', 'debit', 'GBP'),
  ('system', 'settlement', 'debit', 'JPY'),
  ('system', 'settlement', 'debit', 'USD')
ON CONFLICT (name, currency)
WHERE
  kind = 'system' DO NOTHING;

-- Replaces entries_account_id_idx; includes id so per-account scans can read in insertion order.
CREATE INDEX entries_account_id_id_idx ON entries (account_id, id);

DROP INDEX entries_account_id_idx;

COMMIT;
