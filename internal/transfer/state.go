package transfer

import "slices"

type State string

const (
	Pending      State = "pending"
	FundsHeld    State = "funds_held"
	Completed    State = "completed"
	Compensating State = "compensating"
	Failed       State = "failed"
	Reversed     State = "reversed"
)

var transitions = map[State][]State{
	Pending:      {FundsHeld, Failed},
	FundsHeld:    {Completed, Compensating},
	Compensating: {Reversed},
}

func (s State) CanBecome(next State) bool {
	return slices.Contains(transitions[s], next)
}

func (s State) Final() bool {
	return len(transitions[s]) == 0
}
