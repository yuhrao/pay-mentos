SELECT
  state,
  count(*),
  round(percentile_cont(0.5) WITHIN GROUP (ORDER BY ms)) AS p50,
  round(percentile_cont(0.95) WITHIN GROUP (ORDER BY ms)) AS p95,
  round(percentile_cont(0.99) WITHIN GROUP (ORDER BY ms)) AS p99
FROM (
  SELECT
    state,
    1000 * EXTRACT(epoch FROM updated_at - created_at) AS ms
  FROM
    transfers
  WHERE
    created_at > now() - interval '2 minutes'
) AS t
GROUP BY
  state;
