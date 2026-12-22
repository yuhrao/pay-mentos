package transfer

import "slices"

// State is where a transfer is in its saga.
type State string

const (
	Pending      State = "pending"
	InReview     State = "in_review"
	FundsHeld    State = "funds_held"
	Completed    State = "completed"
	Compensating State = "compensating"
	Failed       State = "failed"
	Reversed     State = "reversed"
)

var _transitions = map[State][]State{
	Pending:      {FundsHeld, InReview, Failed},
	InReview:     {FundsHeld, Compensating},
	FundsHeld:    {Completed, Compensating},
	Compensating: {Reversed},
}

func (s State) CanBecome(next State) bool {
	return slices.Contains(_transitions[s], next)
}

func (s State) Final() bool {
	return len(_transitions[s]) == 0
}
