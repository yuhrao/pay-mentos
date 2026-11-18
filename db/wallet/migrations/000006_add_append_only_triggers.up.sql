BEGIN;

-- The ledger is append-only: mistakes are fixed with a reversing transaction.
CREATE OR REPLACE FUNCTION forbid_ledger_changes () RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only, post a reversing transaction instead', TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END;
$$;

DROP TRIGGER IF EXISTS transactions_append_only ON transactions;
CREATE TRIGGER transactions_append_only
BEFORE UPDATE OR DELETE ON transactions FOR EACH ROW
EXECUTE FUNCTION forbid_ledger_changes ();

DROP TRIGGER IF EXISTS entries_append_only ON entries;
CREATE TRIGGER entries_append_only
BEFORE UPDATE OR DELETE ON entries FOR EACH ROW
EXECUTE FUNCTION forbid_ledger_changes ();

COMMIT;
