package auth_test

import (
	"strings"
	"testing"

	"github.com/yuhrao/paymentos/internal/auth"
)

const password = "correct horse battery staple"

func TestPassword(t *testing.T) {
	t.Parallel()
	hash, err := auth.HashPassword(t.Context(), password)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Errorf("hash = %s, want a PHC string with the default params", hash)
	}

	again, err := auth.HashPassword(t.Context(), password)
	if err != nil || again == hash {
		t.Fatalf("second hash: %s, %v: want a different hash", again, err)
	}

	testCases := []struct {
		desc, password, hash string
		match                bool
	}{
		{desc: "right password", password: password, hash: hash, match: true},
		{desc: "right password, other salt", password: password, hash: again, match: true},
		{desc: "one letter more", password: password + "s", hash: hash, match: false},
		{desc: "other case", password: strings.ToUpper(password), hash: hash, match: false},
		{desc: "empty", password: "", hash: hash, match: false},
	}
	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			match, err := auth.VerifyPassword(t.Context(), tc.password, tc.hash)
			if err != nil || match != tc.match {
				t.Errorf("match = %t, %v; want %t", match, err, tc.match)
			}
		})
	}

	if _, err := auth.VerifyPassword(t.Context(), password, "$2a$10$notargon"); err == nil {
		t.Error("a hash in another format verified without an error")
	}
}
