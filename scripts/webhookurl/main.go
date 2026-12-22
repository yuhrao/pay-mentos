// Prints the URL Webhook Tester catches our webhooks at, in development,
// creating it when there is none yet. A plain Go program, so there is nothing
// to install: mise run dev:webhook-url
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// Webhook Tester picks random IDs and lists none, so the one in use is
	// kept here: the next run, and mise run emulate, reuse the same URL.
	_idFile = ".webhook-tester-id"
)

// Webhook Tester's API, as this machine reaches it.
var _tester = "http://localhost:8090"

var _client = &http.Client{Timeout: 10 * time.Second}

// binID is the ID in idFile when Webhook Tester still has it, else a new one.
func binID() (string, error) {
	if b, err := os.ReadFile(_idFile); err == nil {
		id := strings.TrimSpace(string(b))
		res, err := _client.Get(_tester + "/api/bins/" + id)
		if err != nil {
			return "", err
		}
		res.Body.Close()
		if res.StatusCode == http.StatusOK {
			return id, nil
		}
		// Gone with its volume: mise dev reset removes volumes.
	}

	res, err := _client.Post(_tester+"/api/bins", "", nil)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var bin struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&bin); err != nil || bin.ID == "" {
		return "", fmt.Errorf("could not create a URL: %s", res.Status)
	}
	return bin.ID, os.WriteFile(_idFile, []byte(bin.ID), 0o600)
}

func main() {
	id, err := binID()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Webhook Tester:", err)
		os.Exit(1)
	}
	fmt.Printf("Webhook Tester UI:  %s\n", _tester)
	fmt.Printf("Webhook URL:        http://webhook-tester:8080/hook/%s (from Docker, where our services run)\n", id)
	fmt.Printf("                   %s/hook/%s (from this machine)\n", _tester, id)
	fmt.Printf("                   %s/view/%s (from this machine)\n", _tester, id)
}
