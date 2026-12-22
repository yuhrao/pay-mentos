package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// A Webhook Tester that has created one bin, "fresh": any other ID answers
// 404, as a bin that went with its volume does.
func fakeTester(t *testing.T) {
	t.Helper()
	created := false
	_tester = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/bins":
			created = true
			fmt.Fprint(w, `{"id":"fresh"}`)
		case r.URL.Path == "/api/bins/fresh" && created:
			fmt.Fprint(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})).URL
	t.Cleanup(func() { _tester = "http://localhost:8090" })
}

func TestBinID(t *testing.T) {
	fakeTester(t)
	t.Chdir(t.TempDir()) // idFile lands in a scratch directory

	// No file yet: a new bin, its ID written down.
	if id, err := binID(); err != nil || id != "fresh" {
		t.Fatalf("no file yet: %q, %v; want a new bin", id, err)
	}
	if b, err := os.ReadFile(_idFile); err != nil || string(b) != "fresh" {
		t.Fatalf("file %q, %v; want the new bin's ID", b, err)
	}
	// The bin still there: the same URL, not a new one.
	if id, err := binID(); err != nil || id != "fresh" {
		t.Fatalf("live bin in the file: %q, %v; want it reused", id, err)
	}
	// Lost with its volume: a new one replaces it in the file.
	if err := os.WriteFile(_idFile, []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := binID(); err != nil || id != "fresh" {
		t.Fatalf("lost bin in the file: %q, %v; want a new one", id, err)
	}
}
