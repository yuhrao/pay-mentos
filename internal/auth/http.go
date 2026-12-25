package auth

import (
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
)

// The API's JSON shapes.
type (
	credentials struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	refreshRequest struct {
		RefreshToken string `json:"refresh_token"`
	}
	userResponse struct {
		ID        uuid.UUID `json:"id"`
		Email     string    `json:"email"`
		CreatedAt time.Time `json:"created_at"`
		Roles     []string  `json:"roles"`
	}
	// tokenResponse has the shape of an OAuth 2.0 token response, which
	// client libraries already know how to read.
	tokenResponse struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"` // seconds
		RefreshToken string `json:"refresh_token"`
	}
)

func toUserResponse(u User) userResponse {
	return userResponse(u)
}

// Handler serves the auth API over HTTP.
type Handler struct {
	svc      *Service
	verifier *authn.Verifier
}

// NewHandler returns a Handler that serves svc. verifier checks the access
// tokens of requests to protected routes.
func NewHandler(svc *Service, verifier *authn.Verifier) *Handler {
	return &Handler{svc: svc, verifier: verifier}
}

// Register adds the auth API's routes to mux. It accepts anything with
// ServeMux-compatible route registration, so both the platform HTTPServer and
// a plain *http.ServeMux (tests) work.
func (h *Handler) Register(mux interface {
	Handle(pattern string, handler http.Handler)
},
) {
	mux.Handle("POST /v1/auth/register", httpx.HandlerFunc(h.registerUser))
	mux.Handle("POST /v1/auth/login", httpx.HandlerFunc(h.login))
	mux.Handle("POST /v1/auth/refresh", httpx.HandlerFunc(h.refresh))
	mux.Handle("POST /v1/auth/logout", httpx.HandlerFunc(h.logout))
	mux.Handle("GET /v1/auth/me", h.verifier.Require(httpx.HandlerFunc(h.me)))
	mux.Handle("GET /v1/auth/users", h.admin(h.listUsers))
	mux.Handle("POST /v1/auth/users", h.admin(h.createUser))
	mux.Handle("POST /v1/auth/users/{id}/impersonate", h.admin(h.impersonate))
}

// RegisterInternal adds the routes for our own services to mux. The gateway
// never routes /internal/ to us.
func (h *Handler) RegisterInternal(mux interface {
	Handle(pattern string, handler http.Handler)
},
) {
	mux.Handle("GET /internal/users/{id}", httpx.HandlerFunc(h.user))
}

func (h *Handler) admin(fn httpx.HandlerFunc) http.Handler {
	return h.verifier.Require(authn.RequireRole("admin")(fn))
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := h.svc.Users(r.Context())
	if err != nil {
		return err
	}
	response := make([]userResponse, len(users))
	for i, user := range users {
		response[i] = toUserResponse(user)
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"users": response})
	return nil
}

func (h *Handler) createUser(w http.ResponseWriter, r *http.Request) error {
	return h.registerUser(w, r)
}

func (h *Handler) impersonate(w http.ResponseWriter, r *http.Request) error {
	target, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrUserNotFound
	}
	admin, _ := authn.UserID(r.Context())
	tokens, err := h.svc.Impersonate(r.Context(), target)
	if err != nil {
		return err
	}
	slog.WarnContext(r.Context(), "admin impersonated user", "admin_id", admin, "target_id", target)
	writeTokens(w, r, tokens)
	return nil
}

func (h *Handler) registerUser(w http.ResponseWriter, r *http.Request) error {
	var req credentials

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	u, err := h.svc.Register(r.Context(), req.Email, req.Password)
	if err != nil {
		return err
	}

	httpx.WriteJSON(w, r, http.StatusCreated, toUserResponse(u))

	return nil
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) error {
	var req credentials

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	tokens, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		return err
	}

	writeTokens(w, r, tokens)

	return nil
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) error {
	var req refreshRequest

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	tokens, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		return err
	}

	writeTokens(w, r, tokens)

	return nil
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) error {
	var req refreshRequest

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	err := h.svc.Logout(r.Context(), req.RefreshToken)
	if err != nil {
		return err
	}

	w.WriteHeader(http.StatusNoContent)

	return nil
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) error {
	id, _ := authn.UserID(r.Context())
	u, err := h.svc.User(r.Context(), id)
	if err != nil {
		return err
	}

	httpx.WriteJSON(w, r, http.StatusOK, toUserResponse(u))
	return nil
}

// user returns any user, by ID, for services like notification that only
// know IDs. The route in RegisterInternal is who may ask: behind mTLS.
func (h *Handler) user(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return ErrUserNotFound
	}
	u, err := h.svc.User(r.Context(), id)
	if err != nil {
		return err
	}

	httpx.WriteJSON(w, r, http.StatusOK, toUserResponse(u))
	return nil
}

func writeTokens(w http.ResponseWriter, r *http.Request, tokens Tokens) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, tokenResponse{
		AccessToken:  tokens.Access,
		TokenType:    "Bearer",
		ExpiresIn:    int(tokens.ExpiresIn.Seconds()),
		RefreshToken: tokens.Refresh,
	})
}
