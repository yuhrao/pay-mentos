// Package config reads environment variables, with defaults, validation
// and every problem reported at once.

package config

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Env reads typed values from environment variables. It doesn't stop at the
// first problem: it collects them all, so a misconfigured service reports
// everything that's wrong in one go.
type Env struct {
	lookup   func(key string) (string, bool)
	problems []string
}

// New returns an Env that reads variables with lookup, which is os.LookupEnv
// in a real service. Tests pass a function backed by a map.
func New(lookup func(key string) (string, bool)) *Env {
	return &Env{lookup: lookup}
}

func (env *Env) get(key string) (string, bool) {
	value, _ := env.lookup(key)
	value = strings.TrimSpace(value)

	return value, value != ""
}

func (env *Env) Invalid(key, problem string) {
	env.problems = append(env.problems, key+": "+problem)
}

func (env *Env) Err() error {
	if len(env.problems) == 0 {
		return nil
	}
	return errors.New("invalid configuration:\n  " + strings.Join(env.problems, "\n  "))
}

func (env *Env) String(key, def string) string {
	if value, ok := env.get(key); ok {
		return value
	}

	return def
}

func (env *Env) Required(key string) string {
	value, ok := env.get(key)
	if !ok {
		env.Invalid(key, "required, but not set")
	}

	return value
}

func (env *Env) OneOf(key, def string, allowed ...string) string {
	value := env.String(key, def)

	if !slices.Contains(allowed, value) {
		env.Invalid(key, fmt.Sprintf("%q is not one of %s", value, strings.Join(allowed, ", ")))
	}

	return value
}

// Parse reads key from env with parse, falling back to def when it is
// unset; an invalid value is reported on env and def is returned.
func Parse[T any](env *Env, key string, def T, parse func(string) (T, error)) T {
	value, ok := env.get(key)
	if !ok {
		return def
	}
	parsed, err := parse(value)
	if err != nil {
		env.Invalid(key, fmt.Sprintf("invalid value %q", value))
		return def
	}

	return parsed
}

func (env *Env) Int(key string, def int) int {
	return Parse(env, key, def, strconv.Atoi)
}

func (env *Env) Duration(key string, def time.Duration) time.Duration {
	return Parse(env, key, def, time.ParseDuration)
}
