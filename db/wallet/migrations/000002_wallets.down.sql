BEGIN;

-- Reverse of 000002_wallets.up.sql, in reverse order.

-- Restore the original single-column account index.
CREATE INDEX entries_account_id_idx ON entries (account_id);
DROP INDEX entries_account_id_id_idx;

DROP INDEX accounts_wallet_owner_currency_idx;
DROP INDEX accounts_system_name_currency_idx;

ALTER TABLE accounts
DROP CONSTRAINT accounts_kind_owner_check;

-- The settlement system accounts inserted by the up migration are kept:
-- dropping them would violate the entries FK once the ledger is in use.
-- With the kind column gone they revert to plain accounts with owner_id NULL,
-- which is exactly how system accounts were represented before this migration.
ALTER TABLE accounts
DROP COLUMN kind;

DROP TYPE account_kind;

COMMIT;
