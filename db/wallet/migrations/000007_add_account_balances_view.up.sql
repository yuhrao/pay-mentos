BEGIN;

-- Balances are derived from entries, never stored.
CREATE OR REPLACE VIEW account_balances AS
SELECT
  a.id AS account_id,
  a.name,
  a.currency,
  coalesce(
    sum(
      CASE
        WHEN e.direction = a.normal_balance THEN e.amount
        ELSE - e.amount
      END
    ),
    0
  )::bigint AS balance
FROM
  accounts a
  LEFT JOIN entries e ON e.account_id = a.id
GROUP BY
  a.id;

COMMIT;
