package auth_test

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/yuhrao/paymentos/internal/auth"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/postgres"
)

func TestAdminUserAPI(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("integration test")
	}

	pool, err := postgres.NewPool(t.Context(), postgresURL, 4)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	pub, key, _ := ed25519.GenerateKey(nil)
	signer := auth.NewSigner(key, 15*time.Minute)
	svc := auth.NewService(pool, signer, 24*time.Hour)
	verifier := authn.NewVerifier(pub)
	mux := http.NewServeMux()
	auth.NewHandler(svc, verifier).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	admin, err := svc.Register(t.Context(), uuid.NewV7().String()+"@example.com", password)
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE users SET roles = '{admin}' WHERE id = $1", admin.ID); err != nil {
		t.Fatalf("grant admin: %v", err)
	}
	customer, err := svc.Register(t.Context(), uuid.NewV7().String()+"@example.com", password)
	if err != nil {
		t.Fatalf("register customer: %v", err)
	}
	adminTokens := login(t, svc, admin.Email)
	customerTokens := login(t, svc, customer.Email)

	request := func(method, path, token, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		return resp
	}

	resp := request(http.MethodGet, "/v1/auth/users", customerTokens.Access, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("customer list status = %d, want 403", resp.StatusCode)
	}

	resp = request(http.MethodGet, "/v1/auth/users", adminTokens.Access, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin list status = %d, want 200", resp.StatusCode)
	}
	var list struct {
		Users []struct {
			ID           uuid.UUID `json:"id"`
			Email        string    `json:"email"`
			Roles        []string  `json:"roles"`
			PasswordHash string    `json:"password_hash"`
		} `json:"users"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode users: %v", err)
	}
	resp.Body.Close()
	var foundAdmin bool
	for _, user := range list.Users {
		if user.PasswordHash != "" {
			t.Error("user list exposed a password hash")
		}
		if user.ID == admin.ID {
			foundAdmin = len(user.Roles) == 1 && user.Roles[0] == "admin"
		}
	}
	if !foundAdmin {
		t.Error("user list did not include the admin role")
	}

	email := uuid.NewV7().String() + "@example.com"
	resp = request(http.MethodPost, "/v1/auth/users", adminTokens.Access,
		`{"email":"`+email+`","password":"`+password+`"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d, want 201", resp.StatusCode)
	}
	var created struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created user: %v", err)
	}
	resp.Body.Close()

	resp = request(http.MethodPost, "/v1/auth/users/"+created.ID.String()+"/impersonate", adminTokens.Access, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("impersonate status = %d, want 200", resp.StatusCode)
	}
	var tokens struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tokens); err != nil {
		t.Fatalf("decode tokens: %v", err)
	}
	resp.Body.Close()
	impersonated, err := verifier.Verify(tokens.Access)
	if err != nil {
		t.Fatalf("verify impersonated token: %v", err)
	}
	if impersonated.ID != created.ID || tokens.Refresh == "" {
		t.Errorf("impersonation returned the wrong session")
	}
	if len(impersonated.Roles) != 0 {
		t.Errorf("impersonated roles = %v, want the customer's roles", impersonated.Roles)
	}
}
