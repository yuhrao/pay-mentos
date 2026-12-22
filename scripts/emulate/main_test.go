package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"
)

// reply writes a JSON body to the client.
func reply(w http.ResponseWriter, body string) {
	_, _ = fmt.Fprint(w, body)
}

var isID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// fakeGateway answers like the gateway and the services behind it do, records
// the requests as "METHOD /path" (IDs blanked) and expects the access token
// "token" on everything but the public auth routes. While limited is on, the
// public auth routes answer 429, as the gateway's per-IP limit makes them.
func fakeGateway(t *testing.T, limited *atomic.Bool) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+isID.ReplaceAllString(r.URL.Path, "{id}"))
		mu.Unlock()

		public := r.URL.Path == "/v1/auth/register" || r.URL.Path == "/v1/auth/login" || r.URL.Path == "/v1/auth/refresh"
		if !public && r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("%s %s: Authorization %q, want the current access token", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case public && limited.Load():
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		case r.URL.Path == "/v1/auth/register":
			w.WriteHeader(http.StatusCreated)
			reply(w, `{}`)
		case public: // login and refresh hand out tokens
			reply(w, `{"access_token":"token","refresh_token":"refresh","expires_in":900}`)
		case r.Method == http.MethodPost && (r.URL.Path == "/v1/wallets" || r.URL.Path == "/v1/transfers"):
			reply(w, `{"id":"`+uuid.New().String()+`"}`)
		default:
			reply(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	_gateway = srv.URL
	t.Cleanup(func() { _gateway = "http://localhost:8080" })
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

// waitUntil fails the test unless a request s reaches the fake gateway in time.
func waitUntil(t *testing.T, seen func() []string, s string) {
	t.Helper()
	for range 400 {
		for _, got := range seen() {
			if got == s {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no %s request: %v", s, seen())
}

// fastTicks makes users act every millisecond or so, in a cancelable context.
func fastTicks(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	old := _tick
	_tick = time.Millisecond
	t.Cleanup(func() { _tick = old })
	return ctx, cancel
}

func count(seen []string, s string) int {
	n := 0
	for _, got := range seen {
		if got == s {
			n++
		}
	}
	return n
}

func TestUserUsesTheAppUntilStopped(t *testing.T) {
	_, seen := fakeGateway(t, &atomic.Bool{})
	ctx, cancel := fastTicks(t)
	wallets := &registry{}
	_hookURL = "http://webhook-tester:8080/hook/test"
	t.Cleanup(func() { _hookURL = "" })

	done := make(chan struct{})
	go func() {
		defer close(done)
		u := &user{email: "a@example.com", _password: _password}
		if err := u.signUp(ctx, &api{client: http.DefaultClient}, wallets); err != nil {
			t.Error(err)
			return
		}
		u.loop(ctx, &api{client: http.DefaultClient}, wallets)
	}()
	waitUntil(t, seen, "GET /v1/wallets/{id}/balance")
	cancel()
	<-done

	waitUntil(t, seen, "POST /v1/webhooks/endpoints") // signed up with a webhook URL
	n := len(seen())
	time.Sleep(20 * time.Millisecond)
	if got := len(seen()); got != n {
		t.Errorf("%d requests after stopping, want the same %d", got, n)
	}
}

func TestUserRefreshesAnExpiringToken(t *testing.T) {
	var limited atomic.Bool
	_, seen := fakeGateway(t, &limited)
	ctx, cancel := fastTicks(t)
	wallets := &registry{}
	a := &api{client: http.DefaultClient, retryAfter: time.Second}

	// The token expired: the loop must swap it with a refresh, not a login.
	u := &user{email: "a@example.com", _password: _password, token: "stale", refresh: "refresh", wallet: uuid.New().String()}
	done := make(chan struct{})
	limited.Store(true) // and wait out the rate limit instead of giving up
	go func() {
		defer close(done)
		u.loop(ctx, a, wallets)
	}()
	waitUntil(t, seen, "POST /v1/auth/refresh") // refused while limited
	limited.Store(false)
	waitUntil(t, seen, "GET /v1/wallets/{id}/balance") // only once it got a token
	cancel()
	<-done

	if got := count(seen(), "POST /v1/auth/refresh"); got < 2 {
		t.Errorf("%d refreshes, want the refused one and a retry", got)
	}
	for _, s := range seen() {
		if s == "POST /v1/auth/login" {
			t.Error("logged in again instead of refreshing")
		}
	}
}
