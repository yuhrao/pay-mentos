// Seeds wallets/auth with bulk data via the running HTTP services.
// Usage: go run ./scripts/seed   (env: USERS, CURRENCIES, DEPOSITS_PER_WALLET,
//
//	TRANSFERS_PER_USER, CONCURRENCY, AUTH_URL, WALLET_URL)
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
	"uuid"

	"github.com/brianvoe/gofakeit/v7"
)

var (
	authURL   = envOr("AUTH_URL", "http://localhost:8082")
	walletURL = envOr("WALLET_URL", "http://localhost:8081")
	password  = "seed-data-password-1"
)

var (
	users             = envOrInt("USERS", 100)
	currencies        = []string{"USD", "EUR"} // one wallet per user per currency
	depositsPerWallet = envOrInt("DEPOSITS_PER_WALLET", 30)
	transfersPerUser  = envOrInt("TRANSFERS_PER_USER", 20)
	concurrency       = envOrInt("CONCURRENCY", 20)
	failed            int
	failMu            sync.Mutex
)

type wallet struct {
	token    string
	id       uuid.UUID
	currency string
}

type user struct {
	token string
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
}

type walletResponse struct {
	ID uuid.UUID `json:"id"`
}

type depositResponse struct {
	WalletID uuid.UUID `json:"wallet_id"`
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func envOrInt(name string, fallback int) int {
	if v := os.Getenv(name); v != "" {
		n, err := strconv.Atoi(v)
		if err == nil {
			return n
		}
	}
	return fallback
}

func envOrCurrencies(name string, fallback []string) []string {
	if v := os.Getenv(name); v != "" {
		return []string{v}
	}
	return fallback
}

func fail(err error) {
	failMu.Lock()
	failed++
	if failed <= 20 {
		slog.Warn("request failed", "err", err)
	}
	failMu.Unlock()
}

func request(url string, body any, headers map[string]string, out any) error {
	var payload io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(http.MethodPost, url, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		warn(url, res, string(body))
		return fmt.Errorf("status %s", res.Status)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, res.Body)
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func warn(url string, res *http.Response, body string) {
	failMu.Lock()
	failed++
	if failed <= 20 {
		slog.Warn("request failed", "url", url, "status", res.StatusCode, "body", body)
	}
	failMu.Unlock()
}

func bearer(token string) map[string]string {
	return map[string]string{
		"Authorization":   "Bearer " + token,
		"Idempotency-Key": uuid.New().String(),
	}
}

// jobs fans out over work items with a bounded worker pool.
func jobs[T any](items []T, run func(item T)) {
	var wg sync.WaitGroup
	var next int
	var nextMu sync.Mutex
	for range concurrency {
		wg.Go(func() {
			for {
				nextMu.Lock()
				i := next
				next++
				nextMu.Unlock()
				if i >= len(items) {
					return
				}
				run(items[i])
			}
		})
	}
	wg.Wait()
}

// seq returns 0..n-1 as distinct work items.
func seq(n int) []int {
	items := make([]int, n)
	for i := range items {
		items[i] = i
	}
	return items
}

func main() {
	currencies = envOrCurrencies("CURRENCIES", currencies)

	// ---- 1. register + login ------------------------------------------------

	log := slog.Default()
	runID := fmt.Sprintf("%d", time.Now().UnixNano())

	log.Info("registering users", "count", users)
	allUsers := make([]user, 0, users)
	jobs(seq(users), func(i int) {
		// gofakeit doesn't guarantee uniqueness, so tag emails with the run ID
		email := fmt.Sprintf("seed-%s-%d+%s", runID, i, gofakeit.Email())
		if err := request(authURL+"/v1/auth/register", credentials{Email: email, Password: password}, nil, nil); err != nil {
			return // already counted by request
		}
		var tokens tokenResponse
		if err := request(authURL+"/v1/auth/login", credentials{Email: email, Password: password}, nil, &tokens); err != nil {
			return
		}
		failMu.Lock()
		allUsers = append(allUsers, user{token: tokens.AccessToken})
		failMu.Unlock()
	})
	log.Info("users logged in", "count", len(allUsers))

	// ---- 2. wallets ---------------------------------------------------------

	log.Info("creating wallets", "users", len(allUsers), "per_user", len(currencies))
	wallets := make([]wallet, 0, len(allUsers)*len(currencies))
	jobs(allUsers, func(u user) {
		for _, currency := range currencies {
			var acc walletResponse
			if err := request(walletURL+"/v1/wallets", map[string]string{"currency": currency}, map[string]string{"Authorization": "Bearer " + u.token}, &acc); err != nil {
				continue
			}
			failMu.Lock()
			wallets = append(wallets, wallet{token: u.token, id: acc.ID, currency: currency})
			failMu.Unlock()
		}
	})
	log.Info("wallets created", "count", len(wallets))

	// ---- 3. deposits --------------------------------------------------------

	log.Info("creating deposits", "wallets", len(wallets), "per_wallet", depositsPerWallet)
	deposits := make([]depositResponse, 0, len(wallets)*depositsPerWallet)
	jobs(wallets, func(w wallet) {
		for range depositsPerWallet {
			var dep depositResponse
			if err := request(walletURL+fmt.Sprintf("/v1/wallets/%s/deposits", w.id),
				map[string]any{"amount": 1000 + gofakeit.Number(100, 100_000), "currency": w.currency}, bearer(w.token), &dep); err != nil {
				continue
			}
			failMu.Lock()
			deposits = append(deposits, dep)
			failMu.Unlock()
		}
	})

	// ---- 4. transfers -------------------------------------------------------

	log.Info("creating transfers", "users", len(allUsers), "per_user", transfersPerUser)
	deposited := map[uuid.UUID]bool{}
	for _, d := range deposits {
		deposited[d.WalletID] = true
	}
	jobs(allUsers, func(u user) {
		var owned []wallet
		for _, w := range wallets {
			if w.token == u.token && deposited[w.id] {
				owned = append(owned, w)
			}
		}
		if len(owned) == 0 {
			return
		}
		for range transfersPerUser {
			from := owned[rand.IntN(len(owned))]
			var sameCurrency []wallet
			for _, w := range wallets {
				if w.currency == from.currency && w.id != from.id {
					sameCurrency = append(sameCurrency, w)
				}
			}
			if len(sameCurrency) == 0 {
				continue
			}
			to := sameCurrency[rand.IntN(len(sameCurrency))]
			_ = request(walletURL+"/v1/wallets/transfers",
				map[string]any{"from": from.id, "to": to.id, "amount": gofakeit.Number(50, 5000), "currency": from.currency},
				bearer(u.token), nil)
		}
	})

	fmt.Printf("\nsummary: %d users, %d wallets, %d deposits done", len(allUsers), len(wallets), len(deposits))
	if failed > 0 {
		fmt.Printf(", %d requests failed (insufficient-balance transfers are expected)", failed)
	}
	fmt.Println()
}
