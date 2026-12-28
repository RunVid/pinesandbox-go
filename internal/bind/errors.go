// Package bind classifies a bind/attach attempt outcome into the readiness / race /
// terminal classes of bind-decision-table.json, and defines the typed bind errors a
// terminal outcome surfaces. Domain package (under internal/, not internal/base): the
// root SDK re-exports these error types. Pure classification — no I/O, no crypto.
package bind

import (
	"errors"
	"fmt"

	"go.pinesandbox.io/computer/internal/base/problem"
)

// ErrNotBound is the cause of the BindError a Computer handle without a binding returns;
// the root package re-exports it as pinesandbox.ErrNotBound.
var ErrNotBound = errors.New("pinesandbox: Computer has no binding")

// base carries the common fields of every bind error: the HTTP status (0 for a
// transport/deadline failure) and the underlying cause (for errors.Unwrap).
type base struct {
	Status int
	Msg    string
	Cause  error
}

func (b base) Unwrap() error { return b.Cause }

func errMsg(label string, status int, m string) string {
	switch {
	case status != 0 && m != "":
		return fmt.Sprintf("pinesandbox: %s (%d): %s", label, status, m)
	case status != 0:
		return fmt.Sprintf("pinesandbox: %s (%d)", label, status)
	case m != "":
		return fmt.Sprintf("pinesandbox: %s: %s", label, m)
	default:
		return "pinesandbox: " + label
	}
}

// The typed bind errors — distinct, errors.As-able, mirroring the Ruby pinesandbox
// classes and the bind-decision-table error_class names.

// BindError is a generic bind failure (the 409 / catch-all fallback).
type BindError struct{ base }

func (e *BindError) Error() string {
	if e.Status == 0 && e.Cause == ErrNotBound {
		return "pinesandbox: " + e.Msg
	}
	return errMsg("bind failed", e.Status, e.Msg)
}

// BindAuthError: bind_token verification failed (401/403, /errors/bind-rejected).
type BindAuthError struct{ base }

func (e *BindAuthError) Error() string { return errMsg("bind rejected", e.Status, e.Msg) }

// ComputerAlreadyAttachedError: another Computer sandbox holds this Computer's epoch lease.
type ComputerAlreadyAttachedError struct{ base }

func (e *ComputerAlreadyAttachedError) Error() string {
	return errMsg("computer already attached elsewhere", e.Status, e.Msg)
}

// SandboxUnusableError: a single-use Computer sandbox bound elsewhere / tainted — start a
// fresh one, never replay.
type SandboxUnusableError struct{ base }

func (e *SandboxUnusableError) Error() string {
	return errMsg("Computer sandbox cannot be attached", e.Status, e.Msg)
}

// SavedStateUnavailableError: the saved-state service / restore pipeline is unavailable
// (503 / non-epoch bind-restore-failed). bind-decision-table.json still names it
// BrokerUnreachableError.
type SavedStateUnavailableError struct{ base }

func (e *SavedStateUnavailableError) Error() string {
	return errMsg("saved state unavailable", e.Status, e.Msg)
}

// BindTimeoutError: the readiness deadline elapsed before the Computer sandbox became ready
// (produced by the attach loop, not the classifier).
type BindTimeoutError struct{ base }

func (e *BindTimeoutError) Error() string { return errMsg("bind readiness timeout", e.Status, e.Msg) }

// TokenRejectedError: the Computer answered 401 to the Computer token (ct_). Produced by the
// request layer; it wraps the 401 *problem.APIError.
type TokenRejectedError struct{ base }

// Error is the message, then the 401's host, operation and request id.
func (e *TokenRejectedError) Error() string {
	var ae *problem.APIError
	if errors.As(e.Cause, &ae) {
		return "pinesandbox: " + e.Msg + problem.ContextSuffix(ae.Host, ae.Op, ae.RequestID)
	}
	return "pinesandbox: " + e.Msg
}

// Constructors let the bind orchestrator (internal/binder) produce the errors the
// classifier doesn't (the readiness-deadline timeout and restore-restart fallback)
// without reaching the unexported base.

// NewBindTimeoutError builds a BindTimeoutError (the readiness deadline elapsed).
func NewBindTimeoutError(msg string, cause error) *BindTimeoutError {
	return &BindTimeoutError{base{Msg: msg, Cause: cause}}
}

// NewBindError builds a generic BindError (e.g. restore restarts exhausted).
func NewBindError(status int, msg string, cause error) *BindError {
	return &BindError{base{Status: status, Msg: msg, Cause: cause}}
}

// NewTokenRejectedError builds a TokenRejectedError (a 401 on the Computer token).
// cause is wrapped so callers can still errors.As to the underlying *problem.APIError.
func NewTokenRejectedError(status int, msg string, cause error) *TokenRejectedError {
	return &TokenRejectedError{base{Status: status, Msg: msg, Cause: cause}}
}
