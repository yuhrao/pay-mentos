BEGIN;

-- The journal: one row per movement of money.
CREATE TABLE IF NOT EXISTS transactions (
  id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
  description text        NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);

COMMIT;
