BEGIN;

-- Debit or credit: the two sides of every entry.
-- Plain DDL, no idempotency guard: sqlc cannot parse plpgsql DO blocks,
-- and this migration (as schema source for sqlc) must declare the enum
-- for it to generate the EntryDirection Go type.
CREATE TYPE entry_direction AS ENUM ('debit', 'credit');

COMMIT;
