package transfer

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/yuhrao/paymentos/internal/transfer/risk"
	"go.opentelemetry.io/otel"
)

var (
	_tracer = otel.Tracer("github.com/yuhrao/paymentos/internal/transfer")

	_transfersFinished = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "transfers_finished_total",
		Help: "Transfers that reached a final state: completed, failed or reversed.",
	},
		[]string{"state"})
	_stepRetries = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "transfers_step_retries_total",
		Help: "Saga steps that failed, and wil be tried again, by step.",
	},
		[]string{"step"})

	_riskDecisions = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "risk_decisions_total",
		Help: "Transfers the risk engine allowed, sent to review, or denied.",
	},
		[]string{"decision"})
)

func init() {
	for _, s := range []State{Completed, Failed, Reversed} {
		_transfersFinished.WithLabelValues(string(s))
	}

	for _, step := range _saga {
		_stepRetries.WithLabelValues(string(step.name))
	}

	for _, d := range []risk.Decision{risk.Allow, risk.Review, risk.Deny} {
		_stepRetries.WithLabelValues(d.String())
	}
}

func finished(t Transfer) {
	if t.State.Final() {
		_transfersFinished.WithLabelValues(string(t.State)).Inc()
	}
}
