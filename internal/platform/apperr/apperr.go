// Package apperr holds the shared error vocabulary every service maps its // failures to.

package apperr

import (
	"errors"
	"maps"
	"slices"
	"strings"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
)

// ValidationError reports which fields of a request are invalid, and why.
type ValidationError struct {
	Fields map[string]string
}

func (ve *ValidationError) Add(field, problem string) {
	if ve.Fields == nil {
		ve.Fields = make(map[string]string)
	}

	ve.Fields[field] = problem
}

func (ve *ValidationError) Err() error {
	if len(ve.Fields) == 0 {
		return nil
	}

	return ve
}

func (ve *ValidationError) Error() string {
	fields := slices.Sorted(maps.Keys(ve.Fields))
	return "invalid input: " + strings.Join(fields, ", ")
}

// RuleError means a request was valid, but breaks a business rule, like
// spending more than a wallet holds. Code is a stable reason, like
// insufficient_funds, that clients can branch on.
type RuleError struct {
	Code    string
	Message string
}

func (ruleErr *RuleError) Error() string {
	return ruleErr.Message
}

// NewRuleError returns a RuleError. Declare one per rule as a package
// variable, and wrap it to add detail: fmt.Errorf("wallet %s: %w", id, theRule).
func NewRuleError(code, message string) *RuleError {
	return &RuleError{
		Code:    code,
		Message: message,
	}
}
