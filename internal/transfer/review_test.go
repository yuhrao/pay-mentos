package transfer_test

import (
	"slices"
	"testing"
	"time"

	"github.com/yuhrao/paymentos/internal/transfer"
	"github.com/yuhrao/paymentos/internal/transfer/risk"
)

func TestDenied(t *testing.T) {
	t.Parallel()
	s := newSaga(t)
	s.risk.decision = risk.Deny
	tr := s.finish(t, s.create(t).ID)

	if tr.State != transfer.Failed || tr.FailureReason != "risk_declined" {
		t.Errorf("transfer is %s %q, want failed %q", tr.State, tr.FailureReason, "risk_declined")
	}
	if n := s.wallet.calls["hold"]; n != 0 {
		t.Errorf("hold called %d times, want 0: nothing moves", n)
	}
}

func TestReview(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		verdict *transfer.Veredict // nil: nobody decides
		state   transfer.State
		reason  string
		hold    string
		audit   sagaAuditRow // the audit entry the case must leave
	}{
		{
			"approved", &transfer.Veredict{Approve: true, Reviewer: "dana", Note: "called Alice"},
			transfer.Completed, "", "captured",
			sagaAuditRow{actor: "dana", action: "transfer.approve"},
		},
		{
			"rejected", &transfer.Veredict{Reviewer: "dana", Note: "Alice didn't send it"},
			transfer.Reversed, "review_rejected", "released",
			sagaAuditRow{actor: "dana", action: "transfer.reject"},
		},
		{
			"nobody decides", nil,
			transfer.Reversed, "review_timed_out", "released",
			sagaAuditRow{actor: "review timeout", action: "transfer.release", reason: "review_timed_out"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newSaga(t)
			s.risk.decision = risk.Review
			s.store.ReviewTimout = 200 * time.Millisecond

			// The money is held, and then the saga waits.
			id := s.create(t).ID
			if _, err := s.orch.RunOnce(t.Context()); err != nil {
				t.Fatalf("run: %v", err)
			}
			tr, err := s.store.Get(t.Context(), id)
			if hold := s.wallet.holds[id]; err != nil || tr.State != transfer.InReview || hold != "held" {
				t.Fatalf("transfer is %s, hold %q, %v; want in review, held", tr.State, hold, err)
			}

			if tt.verdict != nil {
				if _, err := s.store.Review(t.Context(), tr, *tt.verdict); err != nil {
					t.Fatalf("review: %v", err)
				}
				// A second verdict finds it decided.
				if _, err := s.store.Review(t.Context(), tr, *tt.verdict); err == nil {
					t.Error("second review: err = nil, want ErrNotInReview")
				}
			}
			tr = s.finish(t, tr.ID)
			if tr.State != tt.state || tr.FailureReason != tt.reason {
				t.Errorf("transfer is %s %q, want %s %q", tr.State, tr.FailureReason, tt.state, tt.reason)
			}
			if got := s.wallet.holds[tr.ID]; got != tt.hold {
				t.Errorf("hold is %q, want %q", got, tt.hold)
			}
			if got := s.audits(t, tr.ID); !slices.Equal(got, []sagaAuditRow{tt.audit}) {
				t.Errorf("audit rows = %v, want %v", got, tt.audit)
			}
		})
	}
}
