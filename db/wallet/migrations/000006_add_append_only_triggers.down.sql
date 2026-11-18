BEGIN;

DROP TRIGGER IF EXISTS entries_append_only ON entries;

DROP TRIGGER IF EXISTS transactions_append_only ON transactions;

DROP FUNCTION IF EXISTS forbid_ledger_changes ();

COMMIT;
