package wallet

import (
	"context"
	"encoding/csv"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/yuhrao/paymentos/internal/fx"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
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

// Handler serves the wallet API over HTTP. It only translates: JSON and URLs
// in, calls to the Service, JSON out. The rules live in the Service.
type Handler struct {
	svc  *Service
	keys *idempotency.Store
}

// MuxLike is route registration ServeMux-compatible, so both the platform
// HTTPServer and a bare *http.ServeMux (in tests) can take the wallet routes.
type MuxLike interface {
	Handle(pattern string, handler http.Handler)
}

// NewHandler returns a Handler that serves svc. Requests that move money run
// once per idempotency key, and keys keeps those.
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
	mux.Handle("GET /v1/wallets/{id}/statement.csv", httpx.HandlerFunc(handler.statement))
	mux.Handle("POST /v1/wallets/transfers", httpx.HandlerFunc(handler.transfer))
	mux.Handle("POST /v1/fx/quotes", httpx.HandlerFunc(handler.quote))
	mux.Handle("POST /v1/fx/conversions", httpx.HandlerFunc(handler.convert))
}

// RegisterInternal adds our finance team's reports to mux. The gateway never
// routes /internal/: only our own network can reach it.
func (handler *Handler) RegisterInternal(mux MuxLike) {
	mux.Handle("GET /internal/trial-balance.csv", httpx.HandlerFunc(handler.trialBalance))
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

func toQuote(q FXQuote) quoteResponse {
	return quoteResponse{
		ID:            q.ID,
		Sell:          Money{Amount: q.SellAmount, Currency: q.SellCurrency},
		Buy:           Money{Amount: q.BuyAmount, Currency: q.BuyCurrency},
		Fee:           Money{Amount: q.Fee, Currency: q.SellCurrency},
		Rate:          fx.Rate(q.Rate),
		ExpiresAt:     q.ExpiresAt,
		TransactionID: q.TransactionID,
	}
}

func (handler *Handler) quote(w http.ResponseWriter, r *http.Request) error {
	var req QuoteRequest

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	quote, err := handler.as(r).Quote(r.Context(), caller(r.Context()), req)
	if err != nil {
		return err
	}

	httpx.WriteJSON(w, r, http.StatusCreated, toQuote(quote))

	return nil
}

// convert takes a quote. A retry with the same Idempotency-Key gets the same
// answer; a new request for a used quote gets quote_used.
func (handler *Handler) convert(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		QuoteID uuid.UUID `json:"quote_id"`
	}

	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return err
	}

	return handler.idempotent(w, r, req, func(svc *Service) (idempotency.Response, error) {
		used, err := svc.Convert(r.Context(), caller(r.Context()), req.QuoteID)
		if err != nil {
			return idempotency.Response{}, err
		}

		return idempotency.JSON(http.StatusCreated, toQuote(used))
	})
}

// trialBalance sends finance the trial balance at the end of a day, as CSV:
// every ledger account's debits, credits and balance, and a total for each
// currency, whose balance must be zero.
func (handler *Handler) trialBalance(w http.ResponseWriter, r *http.Request) error {
	var v apperr.ValidationError
	day := date(r, "date", &v)
	if err := v.Err(); err != nil {
		return err
	}
	lines, err := handler.svc.TrialBalance(r.Context(), day.AddDate(0, 0, 1))
	if err != nil {
		return err
	}

	records := [][]string{{"currency", "account", "debits", "credits", "balance"}}
	for _, l := range lines {
		rec := []string{l.Currency, l.Account}
		for _, amount := range []int64{l.Debits, l.Credits, l.Debits - l.Credits} {
			s, err := fx.Format(amount, l.Currency)
			if err != nil {
				return err // nothing is sent yet: still a 500
			}
			rec = append(rec, s)
		}
		records = append(records, rec)
	}
	if err := download(w, "trial-balance-"+day.Format(time.DateOnly)+".csv").WriteAll(records); err != nil {
		abort(r, err)
	}
	return nil
}

// download starts sending a CSV file, called name.
func download(w http.ResponseWriter, name string) *csv.Writer {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store") // someone's money: never in a shared cache
	return csv.NewWriter(w)
}

// abort ends a response that has begun: the client sees a broken download,
// never a short file that looks complete.
func abort(r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "download aborted", "path", r.URL.Path, "err", err)
	panic(http.ErrAbortHandler)
}

// date reads a query parameter that's a day, like 2026-11-30, in UTC. A
// problem goes into v.
func date(r *http.Request, key string, v *apperr.ValidationError) time.Time {
	d, err := time.Parse(time.DateOnly, r.URL.Query().Get(key))
	if err != nil {
		v.Add(key, "must be a date, like 2026-11-30")
	}
	return d
}

// statement sends a wallet's statement for the days from and to, as CSV. It
// streams: the first lines leave before the last ones are read.
func (handler *Handler) statement(w http.ResponseWriter, r *http.Request) error {
	id, err := walletID(r)
	if err != nil {
		return err
	}
	from, to, err := period(r)
	if err != nil {
		return err
	}
	lines, err := handler.as(r).Statement(r.Context(), id, from, to)
	if err != nil {
		return err
	}

	// The status goes out with the first bytes: from here on, an error can
	// only cut the download short.
	out := download(w, "statement-"+from.Format(time.DateOnly)+"-to-"+to.Format(time.DateOnly)+".csv")
	out.Write(StatementHeader)
	for line, err := range lines {
		var rec []string
		if err == nil {
			rec, err = line.Record()
		}
		if err == nil {
			err = out.Write(rec)
		}
		if err != nil {
			abort(r, err)
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		abort(r, err)
	}
	return nil
}

// period reads a statement's first and last days, from and to, both included:
// a year at most.
func period(r *http.Request) (from, to time.Time, err error) {
	var v apperr.ValidationError
	from, to = date(r, "from", &v), date(r, "to", &v)
	if v.Err() == nil && (to.Before(from) || to.After(from.AddDate(1, 0, 0))) {
		v.Add("to", "must be on or after from, and at most a year later")
	}
	return from, to, v.Err()
}
