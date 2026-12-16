-- The opening balance of the shop's statement for October, and its first page,
-- exactly as the wallet asks for them, for the wallet in :wallet.

-- BalanceBefore: every entry before the month, summed, to open the statement.
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF)
SELECT coalesce(sum(CASE WHEN e.direction = a.normal_balance THEN e.amount ELSE -e.amount END), 0)::bigint
FROM entries e JOIN accounts a ON a.id = e.account_id
WHERE e.account_id = :'wallet' AND e.created_at < '2026-10-01';

-- StatementPage: the month's entries from the moment after the (created_at,
-- id) key of 0, oldest first, in the order of the new index — keyset
-- pagination, so the last page is as fast as the first.
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF)
SELECT e.id, e.created_at, e.transaction_id, t.description, e.direction, e.amount
FROM entries e JOIN transactions t ON t.id = e.transaction_id
WHERE e.account_id = :'wallet'
  AND (e.created_at, e.id) > ('2026-10-01', 0) AND e.created_at < '2026-11-01'
ORDER BY e.created_at, e.id
LIMIT 500;
