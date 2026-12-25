package httpx

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync/atomic"
	"time"
)

// Check reports whether something the service needs is reachable.
type Check func(ctx context.Context) error

// Probes answers /healthz (liveness) and /readyz (readiness). Readyz runs
// the checks under their names, and reports draining while the server
// gives live connections time to finish.
type Probes struct {
	logger   *slog.Logger
	checks   map[string]Check
	draining atomic.Bool
}

// NewProbes returns probes whose readiness runs checks, each under its name.
func NewProbes(logger *slog.Logger, checks map[string]Check) *Probes {
	return &Probes{logger: logger, checks: checks}
}

// WithProbes registers GET /healthz and GET /readyz: liveness, and
// readiness that runs the checks. The custom-probe options take precedence
// over these routes whenever both register the same one.
func WithProbes(checks map[string]Check) HTTPServerOption {
	return func(srv *HTTPServer) {
		srv.probes = NewProbes(srv.logger, checks)
		srv.probes.Register(srv.ServeMux)
	}
}

func (p *Probes) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", p.live)
	mux.HandleFunc("GET /readyz", p.ready)
}

func (p *Probes) live(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, r, http.StatusOK, map[string]string{"status": "ok"})
}

func (p *Probes) ready(w http.ResponseWriter, r *http.Request) {
	if p.draining.Load() {
		WriteJSON(w, r, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	var failed []string
	for _, name := range slices.Sorted(maps.Keys(p.checks)) {
		if err := p.checks[name](ctx); err != nil {
			p.logger.WarnContext(ctx, "not ready", "check", name, "err", err)
			failed = append(failed, name)
		}
	}

	if len(failed) > 0 {
		WriteJSON(w, r, http.StatusServiceUnavailable, map[string]any{"status": "unavailable", "failed": failed})
		return
	}

	WriteJSON(w, r, http.StatusOK, map[string]string{"status": "ready"})
}

// Drain makes readiness fail from now on, so the load balancer stops
// sending requests. The delay keeps live connections time to finish.
func (p *Probes) Drain(delay time.Duration) {
	p.draining.Store(true)
	if delay > 0 {
		p.logger.Info("draining: readiness fails from now on", "delay", delay)
		time.Sleep(delay)
	}
}

// Probes returns the server's probes, or nil without WithProbes. Services
// call it for Drain at shutdown.
func (srv *HTTPServer) Probes() *Probes { return srv.probes }
