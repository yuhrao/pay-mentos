package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yuhrao/paymentos/internal/auth/authdb"
	"github.com/yuhrao/paymentos/internal/platform/apperr"
)

var (
	// NOTE: This can allow scan attacks where attackers figure out which emails are registered in the app and can scam users
	// e.g. fake emails
	ErrEmailTaken          = fmt.Errorf("%w: email already registered", apperr.ErrConflict)
	ErrInvalidCredentials  = fmt.Errorf("%w: invalid email or password", apperr.ErrUnauthenticated)
	ErrInvalidRefreshToken = fmt.Errorf("%w: invalid refresh token", apperr.ErrUnauthenticated)
	ErrUserNotFound        = fmt.Errorf("user %w", apperr.ErrNotFound)
)

type User struct {
	ID        uuid.UUID
	Email     string
	CreatedAt time.Time
}

func toUser(u authdb.User) User {
	return User{ID: u.ID, Email: u.Email, CreatedAt: u.CreatedAt}
}

type Tokens struct {
	Access    string
	ExpiresIn time.Duration
	Refresh   string
}

type Service struct {
	pool       *pgxpool.Pool
	q          *authdb.Queries
	signer     *Signer
	refreshTTL time.Duration
	dummyHash  string
}

func NewService(
	pool *pgxpool.Pool,
	q *authdb.Queries,
	signer *Signer,
	refreshTTL time.Duration,
) *Service {
	dummyHash, _ := HashPassword(context.Background(), rand.Text())

	return &Service{
		pool:       pool,
		q:          q,
		signer:     signer,
		refreshTTL: refreshTTL,
		dummyHash:  dummyHash,
	}
}

func (s *Service) Register(ctx context.Context, email, password string) (User, error) {
	email = strings.TrimSpace(email)
	var v apperr.ValidationError
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 254 {
		v.Add("email", "must be an email address, like alice@example.com")
	}

	if n := utf8.RuneCountInString(password); n < 12 || n > 128 {
		v.Add("password", "must be 12 to 128 characters long")
	}

	if err := v.Err(); err != nil {
		return User{}, err
	}

	hash, err := HashPassword(ctx, password)
	if err != nil {
		return User{}, err
	}

	u, err := s.q.CreateUser(ctx, authdb.CreateUserParams{
		Email:        email,
		PasswordHash: hash,
	})

	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return User{}, ErrEmailTaken
	}

	if err != nil {
		return User{}, err
	}

	return toUser(u), nil
}

func (s *Service) Login(ctx context.Context, email, password string) (Tokens, error) {
	u, err := s.q.GetUserByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, pgx.ErrNoRows) {
		// Hash anyway, so this takes as long as a wrong password does
		// Attackers might use the latency for the scan thing as well
		VerifyPassword(ctx, password, s.dummyHash)
		return Tokens{}, ErrInvalidCredentials
	}

	if err != nil {
		return Tokens{}, fmt.Errorf("get user: %w", err)
	}

	ok, err := VerifyPassword(ctx, password, u.PasswordHash)
	if err != nil {
		return Tokens{}, err
	}
	if !ok {
		return Tokens{}, ErrInvalidCredentials
	}

	return s.issue(ctx, s.q, u.ID, uuid.NewV7(), nil)
}

func (s *Service) issue(ctx context.Context,
	queries *authdb.Queries,
	userID uuid.UUID,
	family uuid.UUID,
	parent *uuid.UUID,
) (Tokens, error) {
	now := time.Now()
	access, err := s.signer.Issue(userID, now)
	if err != nil {
		return Tokens{}, err
	}
	refreshToken := newRefreshToken()
	err = queries.CreateRefreshToken(ctx, authdb.CreateRefreshTokenParams{
		UserID:    userID,
		TokenHash: hashToken(refreshToken),
		FamilyID:  family,
		ParentID:  parent,
		ExpiresAt: now.Add(s.refreshTTL),
	})
	if err != nil {
		return Tokens{}, fmt.Errorf("store refresh token: %w", err)
	}

	return Tokens{Access: access, Refresh: refreshToken, ExpiresIn: s.signer.ttl}, nil
}

func (s *Service) Refresh(ctx context.Context, token string) (Tokens, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Tokens{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)

	q := s.q.WithTx(tx)

	old, err := q.GetRefreshTokenForUpdate(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Tokens{}, ErrInvalidRefreshToken
	}

	if err != nil {
		return Tokens{}, fmt.Errorf("get refresh token: %w", err)
	}

	switch {
	case old.RevokedAt.Valid || !old.ExpiresAt.After(time.Now()):
		return Tokens{}, ErrInvalidRefreshToken
	case old.RotatedAt.Valid:
		// Reuse. Revoke the family, and commit that, even though we fail
		n, err := q.RevokeFamily(ctx, old.FamilyID)
		if err != nil {
			return Tokens{}, fmt.Errorf("revoke family: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return Tokens{}, fmt.Errorf("commit: %w", err)
		}
		slog.WarnContext(ctx, "refresh token reused, family revoked",
			"user_id", old.UserID,
			"family_id", old.FamilyID,
			"revoked", n,
		)
		return Tokens{}, ErrInvalidRefreshToken
	}

	if err := q.RotateRefreshToken(ctx, old.ID); err != nil {
		return Tokens{}, fmt.Errorf("rotate refresh token: %w", err)
	}
	tokens, err := s.issue(ctx, q, old.UserID, old.FamilyID, &old.ID)
	if err != nil {
		return Tokens{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Tokens{}, fmt.Errorf("commit: %w", err)
	}

	return tokens, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if _, err := s.q.RevokeFamilyOf(ctx, hashToken(token)); err != nil {
		return fmt.Errorf("revoke family: %w", err)
	}
	return nil
}

func (s *Service) User(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := s.q.GetUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("get user: %w", err)
	}

	return toUser(u), nil
}
