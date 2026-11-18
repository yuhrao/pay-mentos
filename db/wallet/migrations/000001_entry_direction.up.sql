BEGIN;

-- Debit or credit: the two sides of every entry.
-- CREATE TYPE has no IF NOT EXISTS, so guard it in a DO block.
DO $$
BEGIN
    CREATE TYPE entry_direction AS ENUM('debit', 'credit');
EXCEPTION
    WHEN duplicate_object THEN NULL;
END;
$$;

COMMIT;
