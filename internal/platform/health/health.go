// Package health is a container's health check: our images have no curl,
// and no shell to run one, so the binary checks itself. The /healthz and
// /readyz routes the checks hit live in httpx.
package health

import (
	"fmt"
	"net"
	"net/http"
	"time"
)

// Probe asks the service listening on addr, like :8081, whether it's ready.
func Probe(addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/readyz")
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: %s", resp.Status)
	}

	return nil
}
