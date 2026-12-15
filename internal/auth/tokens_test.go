package auth_test

import (
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
	"github.com/yuhrao/paymentos/internal/auth"
	"github.com/yuhrao/paymentos/internal/platform/authn"
)

func TestAccessToken(t *testing.T) {
	t.Parallel()
	pub, key, _ := ed25519.GenerateKey(nil)
	_, otherKey, _ := ed25519.GenerateKey(nil)
	signer := auth.NewSigner(key, 15*time.Minute)
	verifier := authn.NewVerifier(pub)
	user, now := uuid.NewV7(), time.Now()

	issue := func(s *auth.Signer, user uuid.UUID, at time.Time) string {
		token, err := s.Issue(user, at)
		if err != nil {
			t.Fatalf("issue: %v", err)
		}
		return token
	}

	valid := issue(signer, user, now)

	// forge signs claims the way an attacker would: with any algorithm and
	// any key, and our key's ID in the header.
	forge := func(method jwt.SigningMethod, key any, edit func(*jwt.RegisteredClaims)) string {
		claims := jwt.RegisteredClaims{
			Issuer:    authn.Issuer,
			Subject:   user.String(),
			Audience:  jwt.ClaimStrings{authn.Audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute)),
		}
		if edit != nil {
			edit(&claims)
		}
		token := jwt.NewWithClaims(method, claims)
		token.Header["kid"] = authn.KeyID(pub)
		s, err := token.SignedString(key)
		if err != nil {
			t.Fatalf("forge: %v", err)
		}
		return s
	}

	// Another user's header and claims, with the valid token's signature.
	other := strings.Split(issue(signer, uuid.NewV7(), now), ".")
	swapped := other[0] + "." + other[1] + "." + strings.Split(valid, ".")[2]

	testCases := []struct {
		desc  string
		token string
		ok    bool
	}{
		{desc: "valid", token: valid, ok: true},
		{desc: "expired", token: issue(signer, user, now.Add(-20*time.Minute)), ok: false},
		{desc: "claims swapped", token: swapped, ok: false},
		{desc: "signed with another key", token: forge(jwt.SigningMethodEdDSA, otherKey, nil), ok: false},
		{desc: "alg none", token: forge(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, nil), ok: false},
		{desc: "HS256, public key as secret", token: forge(jwt.SigningMethodHS256, []byte(pub), nil), ok: false},
		{desc: "other audience", token: forge(jwt.SigningMethodEdDSA, key, func(c *jwt.RegisteredClaims) {
			c.Audience = jwt.ClaimStrings{"someone-else"}
		}), ok: false},
		{desc: "no expiry", token: forge(jwt.SigningMethodEdDSA, key, func(c *jwt.RegisteredClaims) {
			c.ExpiresAt = nil
		}), ok: false},
		{desc: "not a JWT", token: "hello", ok: false},
	}
	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			got, err := verifier.Verify(tC.token)
			switch {
			case tC.ok && (err != nil || got.ID != user):
				t.Errorf("Verify = %s, %v; want %s", got, err, user)
			case !tC.ok && !errors.Is(err, authn.ErrInvalidToken):
				t.Errorf("Verify = %s, %v; want ErrInvalidToken", got, err)
			}
		})
	}
}
