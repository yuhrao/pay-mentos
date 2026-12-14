package wallet

type Discrepancy struct {
	Check    string `json:"check"`
	Ref      string `json:"ref"`
	Currency string `json:"currency"`
	Expected int64  `json:"expected"`
	Actual   int64  `json:"actual"`
}

type Reconciliation struct {
	Checks        int           `json:"checks"`
	Discrepancies []Discrepancy `json:"discrepancies"`
}

const signed = `CASE direction WHEN 'debit' THEN amount ELSE -amount END`

var checks = []struct{ name, query string }{
	// Debits equal credits in each currency, over every entry: the trial balance.
	{"trial_balance", `SELECT 'all entries', currency, 0, sum(` + signed + `)::bigint
	FROM entries GROUP BY currency HAVING sum(` + signed + `) <> 0`},
	// And in each transaction.
	{"unbalanced_transaction", `SELECT transaction_id::text, currency, 0, sum(` + signed + `)::bigint
	FROM entries GROUP BY transaction_id, currency HAVING sum(` + signed + `) <> 0`},
	// No customer's wallet is below zero.
	{"overdrawn_wallet", `SELECT b.account_id::text, b.currency, 0, b.balance
	FROM account_balances b JOIN accounts a ON a.id = b.account_id
	WHERE a.kind = 'wallet' AND b.balance < 0`},
	// The holds account has exactly the money of the open holds.
	{"holds_account", `SELECT b.account_id::text, b.currency, coalesce(h.held, 0)::bigint, b.balance
	FROM account_balances b JOIN accounts a ON a.id = b.account_id
	LEFT JOIN (SELECT currency, sum(amount) AS held FROM holds WHERE status = 'held'
		GROUP BY currency) h ON h.currency = b.currency
	WHERE a.kind = 'system' AND a.name = 'holds' AND b.balance <> coalesce(h.held, 0)`},
	// Events leave within five minutes: in seconds, the oldest one waiting.
	{"outbox_lag", `SELECT 'outbox', '', 300, extract(epoch FROM now() - min(created_at))::bigint
	FROM outbox WHERE published_at IS NULL HAVING min(created_at) < now() - interval '5 minutes'`},
}
