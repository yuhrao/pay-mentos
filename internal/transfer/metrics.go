package transfer

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/otel"
)

var tracer = otel.Tracer("github.com/yuhrao/paymentos/internal/transfer")

var (
	transfersFinished = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "transfers_finished_total",
		Help: "Transfers that reached a final state: completed, failed or reversed.",
	},
		[]string{"state"})
	stepRetries = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "transfers_step_retries_total",
		Help: "Saga steps that failed, and wil be tried again, by step.",
	},
		[]string{"step"})
)

func init() {
	for _, s := range []State{Completed, Failed, Reversed} {
		transfersFinished.WithLabelValues(string(s))
	}

	for _, step := range saga {
		stepRetries.WithLabelValues(string(step.name))
	}
}

func finished(t Transfer) {
	if t.State.Final() {
		transfersFinished.WithLabelValues(string(t.State)).Inc()
	}
}
