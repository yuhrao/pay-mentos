BEGIN;

-- Debit or credit: the two sides of every entry.
CREATE TYPE entry_direction AS ENUM ('debit', 'credit');
COMMENT ON TYPE entry_direction IS 'The two sides of every entry: debit or credit.';

-- An account is anything that holds money: a user's wallet, or a
-- system account, like the bank account that deposits come from.
CREATE TABLE accounts (
    id             uuid            PRIMARY KEY DEFAULT gen_random_uuid(),
    -- the user from the auth service; NULL for system accounts
    owner_id       uuid,
    name           text            NOT NULL CHECK (name <> ''),
    currency       text            NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    normal_balance entry_direction NOT NULL,
    created_at     timestamptz     NOT NULL DEFAULT now(),
    UNIQUE (id, currency)
);

COMMENT ON TABLE accounts IS 'An account is anything that holds money: a user''s wallet, or a system account (like the bank account that deposits come from).';
COMMENT ON COLUMN accounts.id IS 'Generated unique identifier.';
COMMENT ON COLUMN accounts.owner_id IS 'The user from the auth service; NULL for system accounts.';
COMMENT ON COLUMN accounts.name IS 'Human-readable account name.';
COMMENT ON COLUMN accounts.currency IS 'ISO 4217 code of the currency this account holds, three uppercase letters.';
COMMENT ON COLUMN accounts.normal_balance IS 'The side this account grows on: debit for assets, credit for liabilities.';
COMMENT ON COLUMN accounts.created_at IS 'When the account was created.';

CREATE INDEX accounts_owner_id_idx ON accounts (owner_id);

-- The journal: one row per movement of money.
CREATE TABLE transactions (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    description text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE transactions IS 'The journal: one row per movement of money.';
COMMENT ON COLUMN transactions.id IS 'Generated unique identifier.';
COMMENT ON COLUMN transactions.description IS 'Human-readable description of the movement.';
COMMENT ON COLUMN transactions.created_at IS 'When the transaction was posted.';

-- One line of a transaction: an amount debited or credited to an account.
CREATE TABLE entries (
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

COMMENT ON TABLE entries IS 'One line of a transaction: an amount debited or credited to an account.';
COMMENT ON COLUMN entries.id IS 'Generated unique identifier (identity column).';
COMMENT ON COLUMN entries.transaction_id IS 'The transaction this line belongs to.';
COMMENT ON COLUMN entries.account_id IS 'The account debited or credited.';
COMMENT ON COLUMN entries.direction IS 'Whether this amount is a debit or a credit to its account.';
COMMENT ON COLUMN entries.amount IS 'Amount in the smallest currency unit; always positive — the side is given by direction.';
COMMENT ON COLUMN entries.currency IS 'Currency of the amount; must match the account''s currency.';
COMMENT ON COLUMN entries.created_at IS 'When the entry was posted.';

-- Postgres does not index foreign keys for us.
CREATE INDEX entries_transaction_id_idx ON entries (transaction_id);
CREATE INDEX entries_account_id_idx ON entries (account_id);

-- A transaction must have entries, and its debits must equal its credits
-- in every currency. Checked at COMMIT, once all the entries exist.
CREATE FUNCTION check_transaction_balanced() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    tx_id uuid;
BEGIN
    IF TG_TABLE_NAME = 'transactions' THEN
        tx_id := NEW.id;
    ELSE
        tx_id := NEW.transaction_id;
    END IF;

    IF NOT EXISTS (SELECT 1 FROM entries WHERE transaction_id = tx_id) THEN
        RAISE EXCEPTION 'transaction % has no entries', tx_id
            USING ERRCODE = 'check_violation';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM entries
        WHERE transaction_id = tx_id
        GROUP BY currency
        HAVING sum(CASE direction WHEN 'debit' THEN amount ELSE -amount END) <> 0
    ) THEN
        RAISE EXCEPTION 'transaction % is not balanced', tx_id
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NULL;
END;
$$;

COMMENT ON FUNCTION check_transaction_balanced() IS 'Raises check_violation if a transaction has no entries, or its debits and credits do not sum to zero in every currency.';

CREATE CONSTRAINT TRIGGER transactions_balanced
    AFTER INSERT ON transactions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_transaction_balanced();

COMMENT ON TRIGGER transactions_balanced ON transactions IS 'Defers to COMMIT so the balance check runs once all entries of the transaction exist.';

CREATE CONSTRAINT TRIGGER entries_balanced
    AFTER INSERT ON entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_transaction_balanced();

COMMENT ON TRIGGER entries_balanced ON entries IS 'Same deferred balance check as transactions_balanced, fired per entry.';

-- The ledger is append-only: mistakes are fixed with a reversing transaction.
CREATE FUNCTION forbid_ledger_changes() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only, post a reversing transaction instead', TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END;
$$;

COMMENT ON FUNCTION forbid_ledger_changes() IS 'Rejects UPDATE and DELETE on the ledger tables with restrict_violation.';

CREATE TRIGGER transactions_append_only
    BEFORE UPDATE OR DELETE ON transactions
    FOR EACH ROW EXECUTE FUNCTION forbid_ledger_changes();

COMMENT ON TRIGGER transactions_append_only ON transactions IS 'Makes transactions append-only: mistakes are fixed with a reversing transaction.';

CREATE TRIGGER entries_append_only
    BEFORE UPDATE OR DELETE ON entries
    FOR EACH ROW EXECUTE FUNCTION forbid_ledger_changes();

COMMENT ON TRIGGER entries_append_only ON entries IS 'Makes entries append-only: mistakes are fixed with a reversing transaction.';

-- Balances are derived from entries, never stored.
CREATE VIEW account_balances AS
SELECT
    a.id AS account_id,
    a.name,
    a.currency,
    coalesce(sum(
        CASE WHEN e.direction = a.normal_balance THEN e.amount ELSE -e.amount END
    ), 0)::bigint AS balance
FROM accounts a
LEFT JOIN entries e ON e.account_id = a.id
GROUP BY a.id;

COMMENT ON VIEW account_balances IS 'Current balance per account, derived from entries — never stored.';
COMMENT ON COLUMN account_balances.account_id IS 'The account this balance belongs to.';
COMMENT ON COLUMN account_balances.name IS 'Account name, from accounts.';
COMMENT ON COLUMN account_balances.currency IS 'Currency of the balance.';
COMMENT ON COLUMN account_balances.balance IS 'Signed balance in the smallest currency unit: entries on the account''s normal_balance side add, the other side subtracts; 0 if the account has no entries.';

COMMIT;
