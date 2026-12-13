package wallet

import (
	"context"
	"net/http"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/yuhrao/paymentos/internal/fx"
	"github.com/yuhrao/paymentos/internal/platform/authn"
	"github.com/yuhrao/paymentos/internal/platform/httpx"
	"github.com/yuhrao/paymentos/internal/platform/idempotency"
)

type (
	walletResponse struct {
		ID        uuid.UUID  `json:"id"`
		OwnerID   *uuid.UUID `json:"owner_id"`
		Currency  string     `json:"currency"`
		CreatedAt time.Time  `json:"created_at"`
	}
	balanceResponse struct {
		WalletID uuid.UUID `json:"wallet_id"`
		Balance  Money     `json:"balance"`
	}
	depositResponse struct {
		TransactionID uuid.UUID `json:"transaction_id"`
		WalletID      uuid.UUID `json:"wallet_id"`
		Amount        Money     `json:"amount"`
		CreatedAt     time.Time `json:"created_at"`
	}
	transferResponse struct {
		TransactionID uuid.UUID `json:"transaction_id"`
		From          uuid.UUID `json:"from"`
		To            uuid.UUID `json:"to"`
		Amount        Money     `json:"amount"`
		CreatedAt     time.Time `json:"created_at"`
	}
	entryResponse struct {
		ID            int64     `json:"id"`
		TransactionID uuid.UUID `json:"transaction_id"`
		Direction     Direction `json:"direction"`
		Amount        Money     `json:"amount"`
		CreatedAt     time.Time `json:"created_at"`
	}
	entriesResponse struct {
		Entries    []entryResponse `json:"entries"`
		NextCursor string          `json:"next_cursor"`
	}
	// A quote, and once it's used, a conversion: the same, with its transaction.
	quoteResponse struct {
		ID            uuid.UUID  `json:"id"`
		Sell          Money      `json:"sell"`
		Buy           Money      `json:"buy"`
		Fee           Money      `json:"fee"`
		Rate          fx.Rate    `json:"rate"`
		ExpiresAt     time.Time  `json:"expires_at"`
		TransactionID *uuid.UUID `json:"transaction_id,omitempty"`
	}
)

func toWallet(a Account) walletResponse {
	return walletResponse{
		ID:        a.ID,
		OwnerID:   a.OwnerID,
		Currency:  a.Currency,
		CreatedAt: a.CreatedAt,
	}
}

type Handler struct {
	svc  *Service
	keys *idempotency.Store
}

type MuxLike interface {
	Handle(pattern string, handler http.Handler)
}

func NewHandler(svc *Service, idempotencyStore *idempotency.Store) *Handler {
	return &Handler{svc: svc, keys: idempotencyStore}
}

// Register accepts anything with ServeMux-compatible route registration, so
// both the platform HTTPServer and a plain *http.ServeMux (tests) work.
func (handler *Handler) Register(mux MuxLike) {
	mux.Handle("POST /v1/wallets", httpx.HandlerFunc(handler.createWallet))
	mux.Handle("GET /v1/wallets/{id}", httpx.HandlerFunc(handler.getWallet))
	mux.Handle("GET /v1/wallets/{id}/balance", httpx.HandlerFunc(handler.getBalance))
	mux.Handle("POST /v1/wallets/{id}/deposits", httpx.HandlerFunc(handler.deposit))
	mux.Handle("GET /v1/wallets/{id}/entries", httpx.HandlerFunc(handler.listEntries))
	mux.Handle("POST /v1/wallets/transfers", httpx.HandlerFunc(handler.transfer))
}

func walletID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil(), ErrWalletNotFound
	}
	return id, nil
}

func caller(ctx context.Context) uuid.UUID {
	user, _ := authn.UserID(ctx)

	return user
}

func (handler *Handler) as(r *http.Request) *Service {
	return handler.svc.AsUser(caller(r.Context()))
}

func (handler *Handler) idempotent(
	w http.ResponseWriter, r *http.Request, req any,
	do func(svc *Service) (idempotency.Response, error),
) error {
	key, err := idempotency.NewKey(r, caller(r.Context()).String(), req)
	if err != nil {
		return err
	}

	resp, err := handler.keys.Run(r.Context(), key, func(tx pgx.Tx) (idempotency.Response, error) {
		return do(handler.as(r).WithTx(tx))
	})
	if err != nil {
		return err
	}

	resp.Write(w)

	return nil
}

func (handler *Handler) createWallet(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Currency string `json:"currency"`
	}

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	acc, err := handler.svc.CreateWallet(r.Context(), caller(r.Context()).String(), req.Currency)
	if err != nil {
		return err
	}

	w.Header().Set("Location", "/v1/wallets/"+acc.ID.String())
	httpx.WriteJSON(w, r, http.StatusCreated, toWallet(acc))

	return nil
}

func (handler *Handler) getWallet(w http.ResponseWriter, r *http.Request) error {
	id, err := walletID(r)
	if err != nil {
		return err
	}

	acc, err := handler.svc.Wallet(r.Context(), id)
	if err != nil {
		return err
	}

	httpx.WriteJSON(w, r, http.StatusOK, toWallet(acc))

	return nil
}

func (handler *Handler) getBalance(w http.ResponseWriter, r *http.Request) error {
	id, err := walletID(r)
	if err != nil {
		return err
	}

	accBalance, err := handler.as(r).Balance(r.Context(), id)
	if err != nil {
		return err
	}

	httpx.WriteJSON(w, r, http.StatusOK, balanceResponse{
		WalletID: accBalance.AccountID,
		Balance: Money{
			Amount:   accBalance.Balance,
			Currency: accBalance.Currency,
		},
	})

	return nil
}

func (handler *Handler) deposit(w http.ResponseWriter, r *http.Request) error {
	id, err := walletID(r)
	if err != nil {
		return err
	}

	var amount Money
	if err := httpx.DecodeJSON(w, r, &amount); err != nil {
		return err
	}

	return handler.idempotent(w, r, amount, func(svc *Service) (idempotency.Response, error) {
		tx, err := svc.Deposit(r.Context(), id, amount)
		if err != nil {
			return idempotency.Response{}, err
		}

		return idempotency.JSON(http.StatusCreated, depositResponse{
			TransactionID: tx.ID,
			WalletID:      id,
			Amount:        amount,
			CreatedAt:     tx.CreatedAt,
		})
	})
}

func (handler *Handler) listEntries(w http.ResponseWriter, r *http.Request) error {
	id, err := walletID(r)
	if err != nil {
		return err
	}

	limit, err := httpx.QueryInt(r, "limit", DefaultPageSize)
	if err != nil {
		return err
	}
	cursor := r.URL.Query().Get("cursor")

	page, err := handler.as(r).Entries(r.Context(), id, cursor, limit)
	if err != nil {
		return err
	}
	resp := entriesResponse{
		Entries:    make([]entryResponse, len(page.Entries)),
		NextCursor: page.NextCursor,
	}

	for index, entry := range page.Entries {
		resp.Entries[index] = entryResponse{
			ID:            entry.ID,
			TransactionID: entry.TransactionID,
			Direction:     entry.Direction,
			Amount:        Money{Amount: entry.Amount, Currency: entry.Currency},
			CreatedAt:     entry.CreatedAt,
		}
	}

	httpx.WriteJSON(w, r, http.StatusOK, resp)

	return nil
}

func (handler *Handler) transfer(w http.ResponseWriter, r *http.Request) error {
	type request struct {
		From     uuid.UUID `json:"from"`
		To       uuid.UUID `json:"to"`
		Amount   int64     `json:"amount"`
		Currency string    `json:"currency"`
	}

	var req request

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	return handler.idempotent(w, r, req, func(svc *Service) (idempotency.Response, error) {
		amount := Money{Amount: req.Amount, Currency: req.Currency}

		tr, err := svc.Transfer(r.Context(), req.From.String(), req.To.String(), amount)
		if err != nil {
			return idempotency.Response{}, err
		}

		return idempotency.JSON(http.StatusCreated, transferResponse(tr))
	})
}
