package risk

import "time"

// Limits are the rules' thresholds, with amounts in US cents. They come from
// the configuration: tuning them is the risk team's job, not a release.
type Limits struct {
	MaxCount      int
	CountWindow   time.Duration
	MaxAmount     int64
	AmountWindow  time.Duration
	ReviewAbove   int64
	FirsTimeAbove int64
	NewWalletAge  time.Duration
}

// Rules returns our rules, in the order they run, with thresholds from l.
func Rules(l Limits) []Rule {
	return []Rule{
		Check{"receiver_frozen", Deny, func(s Signals) bool { return s.ReceiverFrozen }},
		Check{"velocity_count", Deny, func(s Signals) bool { return s.Recent.Count > l.MaxCount }},
		Check{"velocity_amount", Review, func(s Signals) bool { return s.Recent.Amount > l.MaxAmount }},
		Check{"velocity_unknown", Review, func(s Signals) bool { return s.RecentUnknown }},
		Check{"large_amount", Review, func(s Signals) bool { return s.Amount >= l.ReviewAbove }},
		Check{
			"new_wallet", Review, func(s Signals) bool {
				return s.ReceiverAge < l.NewWalletAge && s.Amount > l.FirsTimeAbove
			},
		},
		Check{
			"new_recipient", Review, func(s Signals) bool {
				return !s.PaidBefore && s.Amount > l.FirsTimeAbove
			},
		},
	}
}
