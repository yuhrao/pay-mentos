package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Params are argon2id's cost settings. Every hash records the ones it was
// made with, so we can raise them later, and old hashes still verify.
type Params struct {
	Memory  uint32
	Time    uint32
	Threads uint8
}

// DefaultParams is RFC 9106's second recommendation: 64 MiB of memory, three
// passes and four lanes. About 50 ms here, and very expensive for anyone
// guessing passwords on GPUs.
var DefaultParams = Params{
	Memory:  64 * 1024,
	Time:    3,
	Threads: 4,
}

const (
	_saltLen = 16 // bytes
	_keyLen  = 16 // bytes
)

var errMalformedHash = errors.New("malformed password hash")

var _hashSlots = make(chan struct{}, runtime.GOMAXPROCS(0))

var _b64 = base64.RawStdEncoding

// HashPassword hashes password with argon2id and a new random salt. It
// returns a PHC string, like $argon2id$v=19$m=65536,t=3,p=4$salt$hash, which
// holds everything VerifyPassword needs.
func HashPassword(ctx context.Context, password string) (string, error) {
	salt := make([]byte, _saltLen)
	rand.Read(salt)

	p := DefaultParams
	key, err := derive(ctx, password, salt, p, _keyLen)
	if err != nil {
		return "", err
	}

	a2id := fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		p.Memory,
		p.Time,
		p.Threads,
		_b64.EncodeToString(salt),
		_b64.EncodeToString(key),
	)

	return a2id, nil
}

// VerifyPassword reports whether password matches encoded, a hash made by
// HashPassword. It hashes password again, with the stored salt and params.
func VerifyPassword(ctx context.Context, password, encoded string) (bool, error) {
	params, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}

	other, err := derive(ctx, password, salt, params, uint32(len(key)))
	if err != nil {
		return false, err
	}

	return subtle.ConstantTimeCompare(key, other) == 1, nil
}

func derive(ctx context.Context, password string, salt []byte, params Params, _keyLen uint32) ([]byte, error) {
	select {
	case _hashSlots <- struct{}{}:
		defer func() { <-_hashSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	return argon2.IDKey([]byte(password), salt, params.Time, params.Memory, params.Threads, _keyLen), nil
}

func decodeHash(encoded string) (params Params, salt, key []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return params, nil, nil, errMalformedHash
	}

	if _, err := fmt.Sscanf(parts[3],
		"m=%d,t=%d,p=%d",
		&params.Memory,
		&params.Time,
		&params.Threads,
	); err != nil {
		return params, nil, nil, errMalformedHash
	}

	salt, err = _b64.DecodeString(parts[4])
	if err != nil {
		return params, nil, nil, errMalformedHash
	}

	key, err = _b64.DecodeString(parts[5])
	if err != nil {
		return params, nil, nil, errMalformedHash
	}

	return params, salt, key, nil
}
