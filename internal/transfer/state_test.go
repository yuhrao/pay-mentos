package transfer_test

import (
	"testing"

	"github.com/yuhrao/paymentos/internal/transfer"
)

func TestTransitions(t *testing.T) {
	testCases := []struct {
		desc     string
		from, to transfer.State
		ok       bool
	}{
		{"pending can fund hold", transfer.Pending, transfer.FundsHeld, true},
		{"pending can fail", transfer.Pending, transfer.Failed, true},
		{"pending can't complete: nothing arrives without a hold", transfer.Pending, transfer.Completed, false},
		{"funds-held can complete", transfer.FundsHeld, transfer.Completed, true},
		{"funds-held can compensate", transfer.FundsHeld, transfer.Compensating, true},
		{"funds-held can't fail: the money is still held", transfer.FundsHeld, transfer.Failed, false},
		{"compensating can reverse", transfer.Compensating, transfer.Reversed, true},
		{"compensating can't complete: no changing our mind", transfer.Compensating, transfer.Completed, false},
		{"completed is over: no reversing", transfer.Completed, transfer.Reversed, false},
		{"failed can't go back to pending", transfer.Failed, transfer.Pending, false},
	}
	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			got := tC.from.CanBecome(tC.to)
			if got != tC.ok {
				t.Errorf("%s can become %s = %v, want %v", tC.from, tC.to, got, tC.ok)
			}
		})
	}
	for _, state := range []transfer.State{transfer.Completed, transfer.Failed, transfer.Reversed} {
		if !state.Final() {
			t.Errorf("state %s is finished, want Final() = true", state)
		}
	}
}
