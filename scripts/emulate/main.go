// Emulates people using the system through the gateway until Ctrl+C.
// Each one's webhooks go to Webhook Tester, where we can read them.
// Usage: mise run emulate <users>
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"uuid"

	"github.com/yuhrao/paymentos/internal/webhook"
)

// The gateway the docker compose services expose: every request goes through
// it, as a real user's would.
var _gateway = "http://localhost:8080"

// Where Webhook Tester catches our webhooks, and the file mise run
// dev:webhook-url keeps its bin ID in: the same URL for every run.
const (
	_hookURLPrefix = "http://webhook-tester:8080/hook/"
	_hookIDFile    = ".webhook-tester-id"

	_currency = "USD"
	_password = "emulated-user-password"
)

var (
	_setupWorkers  = 50               // sign-ups at a time: each hashes a password
	_refreshAhead  = 30 * time.Second // refresh an access token this long before it expires
	_tick          = time.Second      // each user acts somewhere within tick to 2*tick
	_progressEvery = 15 * time.Second
)

var errRateLimited = errors.New("rate limited")

// hookURL: every emulated user registers it, for every event.
var _hookURL string

type api struct {
	client *http.Client

	// The gateway limits its public auth routes per IP, and every emulated
	// user shares this machine's address: one such request at a time,
	// each waiting out the limit the previous one ran into.
	public     sync.Mutex
	retryAfter time.Duration

	mu sync.Mutex
	// What happened so far, for the progress lines.
	ok, failed, rateLimited int
}

// call does one JSON request, counts how it went and returns the error for
// the caller. The first failures are logged, the rest only counted.
func (a *api) call(ctx context.Context, method, path string, body any, headers map[string]string, out any) error {
	var payload io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, _gateway+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	status, detail := 0, ""
	var res *http.Response
	res, err = a.client.Do(req)
	if err != nil {
		detail = err.Error()
	} else {
		defer func() { _ = res.Body.Close() }()
		status = res.StatusCode
		body, _ := io.ReadAll(res.Body)
		switch {
		case status >= 300:
			detail = string(body[:min(len(body), 200)])
			err = fmt.Errorf("status %s", res.Status)
		case out != nil:
			err = json.Unmarshal(body, out)
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case status == http.StatusTooManyRequests:
		a.rateLimited++
		err = errRateLimited
		if secs, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil {
			a.retryAfter = time.Duration(secs) * time.Second
		}
	case err == nil:
		a.ok++
	case errors.Is(err, context.Canceled):
		// stopping: not a failure
	default:
		a.failed++
		if a.failed <= 10 {
			slog.Warn("request failed", "path", path, "status", status, "detail", detail)
		}
	}
	return err
}

// callPublic does one of the gateway's public auth requests, however long
// the per-IP limit makes it wait.
func (a *api) callPublic(ctx context.Context, path string, body, out any) error {
	a.public.Lock()
	defer a.public.Unlock()
	for {
		err := a.call(ctx, http.MethodPost, path, body, nil, out)
		if !errors.Is(err, errRateLimited) {
			return err
		}
		if !sleep(ctx, a.retryAfter) {
			return ctx.Err()
		}
	}
}

func (a *api) totals() (ok, failed, rateLimited int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ok, a.failed, a.rateLimited
}

type user struct {
	email, _password string
	token, refresh   string
	expiresAt        time.Time
	wallet           string // the ID of its wallet
}

type tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"` // seconds
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (u *user) signUp(ctx context.Context, a *api, wallets *registry) error {
	if err := a.callPublic(ctx, "/v1/auth/register", credentials{u.email, u._password}, nil); err != nil {
		return err
	}
	if err := u.signIn(ctx, a); err != nil {
		return err
	}
	var w struct {
		ID string `json:"id"`
	}
	err := a.call(ctx, http.MethodPost, "/v1/wallets", map[string]string{"currency": _currency}, u.headers(false), &w)
	if err != nil {
		return err
	}
	u.wallet = w.ID
	wallets.add(w.ID)
	return a.call(ctx, http.MethodPost, "/v1/webhooks/endpoints",
		map[string]any{"url": _hookURL, "event_types": webhook.EventTypes}, u.headers(false), nil)
}

func (u *user) signIn(ctx context.Context, a *api) error {
	var t tokens
	if err := a.callPublic(ctx, "/v1/auth/login", credentials{u.email, u._password}, &t); err != nil {
		return err
	}
	u.keepTokens(t)
	return nil
}

func (u *user) keepTokens(t tokens) {
	u.token, u.refresh = t.AccessToken, t.RefreshToken
	u.expiresAt = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
}

// keepSignedIn swaps the access token for a new one before it expires.
func (u *user) keepSignedIn(ctx context.Context, a *api) {
	if time.Now().Before(u.expiresAt.Add(-_refreshAhead)) {
		return
	}
	var t tokens
	err := a.callPublic(ctx, "/v1/auth/refresh", map[string]string{"refresh_token": u.refresh}, &t)
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil { // e.g. the refresh token was already used: start over
		_ = u.signIn(ctx, a)
		return
	}
	u.keepTokens(t)
}

func (u *user) headers(idempotent bool) map[string]string {
	h := map[string]string{"Authorization": "Bearer " + u.token}
	if idempotent {
		h["Idempotency-Key"] = uuid.New().String()
	}
	return h
}

// loop is what a person does: now and then, for as long as the app runs.
func (u *user) loop(ctx context.Context, a *api, wallets *registry) {
	for sleep(ctx, _tick+rand.N(2*_tick)) {
		u.keepSignedIn(ctx, a)
		switch r := rand.IntN(10); {
		case r < 6: // mostly checking the balance
			_ = a.call(ctx, http.MethodGet, "/v1/wallets/"+u.wallet+"/balance", nil, u.headers(false), nil)
		case r < 8: // topping up now and then keeps the money moving
			_ = a.call(ctx, http.MethodPost, "/v1/wallets/"+u.wallet+"/deposits",
				map[string]any{"amount": 1000 + rand.IntN(49_000), "currency": _currency}, u.headers(true), nil)
		default:
			u.transfer(ctx, a, wallets)
		}
	}
}

// transfer sends money to another user's wallet, then looks up how it went.
func (u *user) transfer(ctx context.Context, a *api, wallets *registry) {
	to := wallets.otherThan(u.wallet)
	if to == "" {
		return
	}
	var t struct {
		ID string `json:"id"`
	}
	err := a.call(ctx, http.MethodPost, "/v1/transfers",
		map[string]any{"from": u.wallet, "to": to, "amount": 50 + rand.IntN(4_951), "currency": _currency},
		u.headers(true), &t)
	if err != nil || t.ID == "" {
		return
	}
	_ = a.call(ctx, http.MethodGet, "/v1/transfers/"+t.ID, nil, u.headers(false), nil)
}

// registry is every wallet the emulated users own, the transfer destinations.
type registry struct {
	mu      sync.Mutex
	wallets []string
}

func (r *registry) add(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wallets = append(r.wallets, id)
}

// otherThan picks a random wallet that isn't own, or "" when there is none.
func (r *registry) otherThan(own string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.wallets) < 2 {
		return ""
	}
	for range 5 {
		if w := r.wallets[rand.IntN(len(r.wallets))]; w != own {
			return w
		}
	}
	return ""
}

// sleep waits for d, unless ctx ends first: false then.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func main() {
	users, err := strconv.Atoi(os.Args[1])
	if err != nil || users < 1 || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mise run emulate <users>")
		os.Exit(2)
	}

	// Ctrl+C (or SIGTERM) stops everyone; a second one kills the process.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	id, err := os.ReadFile(_hookIDFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "no", _hookIDFile+": mise dev start creates it")
		os.Exit(1)
	}
	_hookURL = _hookURLPrefix + strings.TrimSpace(string(id))

	log := slog.Default()
	log.Info("emulating users", "count", users, "gateway", _gateway, "webhooks", _hookURL)

	// Thousands of users share one client: keep enough connections open.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 100
	a := &api{client: &http.Client{Transport: transport, Timeout: 10 * time.Second}, retryAfter: time.Second}
	wallets := &registry{}
	setup := make(chan struct{}, _setupWorkers)
	var active atomic.Int64
	var wg sync.WaitGroup
	runID := time.Now().UnixNano() // keeps emails unique across runs

	for i := range users {
		wg.Go(func() {
			u := &user{email: fmt.Sprintf("emulate-%d-%d@example.com", runID, i), _password: _password}
			setup <- struct{}{}
			err := u.signUp(ctx, a, wallets)
			<-setup
			if err != nil {
				if ctx.Err() == nil {
					log.Warn("user could not sign up", "email", u.email, "err", err)
				}
				return
			}
			active.Add(1)
			u.loop(ctx, a, wallets)
		})
	}

	// Progress lines, until everyone is done.
	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		last, lastAt := 0, time.Now()
		t := time.NewTicker(_progressEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				ok, failed, limited := a.totals()
				log.Info("traffic", "users", active.Load(), "ok", ok, "failed", failed, "rate_limited", limited,
					"rps", int(float64(ok+failed+limited-last)/time.Since(lastAt).Seconds()))
				last, lastAt = ok+failed+limited, time.Now()
			}
		}
	}()

	<-ctx.Done()
	stop()
	wg.Wait()
	<-progressDone
	ok, failed, limited := a.totals()
	fmt.Printf("\nsummary: %d users active, %d requests ok, %d failed, %d rate limited\n",
		active.Load(), ok, failed, limited)
}
