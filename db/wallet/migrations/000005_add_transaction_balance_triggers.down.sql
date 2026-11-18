BEGIN;

DROP TRIGGER IF EXISTS entries_balanced ON entries;

DROP TRIGGER IF EXISTS transactions_balanced ON transactions;

DROP FUNCTION IF EXISTS check_transaction_balanced ();

COMMIT;
