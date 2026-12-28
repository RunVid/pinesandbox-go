// Package controlplane is the project-scoped control plane client: create / inspect /
// destroy / pause / resume a Computer sandbox at https://api.<zone>/sandboxes, authenticated
// with a project JWS (Authorization: Bearer) from a TokenSource. Pine-owned — NOT the base
// gem's lifecycle adapter (which bakes in the wrong API key + a /v1 prefix). Control-plane
// errors are {code,message} (NOT RFC-9457), so this layer maps status → typed error using
// the raw body. Domain package (uses internal/base/{transport,spec}); the root SDK
// re-exports the error types.
package controlplane

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"go.pinesandbox.io/computer/internal/base/problem"
	"go.pinesandbox.io/computer/internal/base/transport"
)

// cpBase carries the common fields of every control-plane error. Host / Op / RequestID are
// the resource-first troubleshooting context (WHICH host, WHICH operation — the sandbox id
// rides the path, e.g. `GET /sandboxes/<id>` — and the gateway's X-Request-Id); they render
// once via the shared ContextSuffix, matching the coordinator/token error shape.
type cpBase struct {
	Status     int
	Code       string // the body's machine `code`, when present
	Msg        string
	Body       string // the raw response body, for support/debugging
	Host       string
	Op         string // "<METHOD> <path>" (query-stripped)
	RequestID  string
	RetryAfter time.Duration // the Retry-After header's integer seconds; 0 when absent or malformed
	// Retryable is the server's retryable: the same request, sent again unchanged, can
	// succeed. From a server that doesn't send it, true only when it set Retry-After.
	Retryable bool
	// Reason refines Code where the server gives one, such as which lifecycle conflict a
	// 409 is.
	Reason string
	Cause  error
}

func (b cpBase) Unwrap() error { return b.Cause }

func (b cpBase) retryable() bool { return b.Retryable }

// Retryable returns the lifecycle server's retry judgment for a control-plane error in
// err's chain, and whether there is one.
func Retryable(err error) (retryable, ok bool) {
	var r interface{ retryable() bool }
	if errors.As(err, &r) {
		return r.retryable(), true
	}
	return false, false
}

func cpErr(b cpBase) string {
	return fmt.Sprintf("pinesandbox: control plane %d: %s", b.Status, b.Msg) +
		problem.ContextSuffix(b.Host, b.Op, b.RequestID)
}

// ControlPlaneError is the generic / unmapped control-plane failure (Ruby ApiError).
type ControlPlaneError struct{ cpBase }

func (e *ControlPlaneError) Error() string { return cpErr(e.cpBase) }

// BadRequestError: 400 — malformed create/lifecycle request.
type BadRequestError struct{ cpBase }

func (e *BadRequestError) Error() string { return cpErr(e.cpBase) }

// UnauthorizedError: 401 — the project JWS was rejected even after a forced refresh.
type UnauthorizedError struct{ cpBase }

func (e *UnauthorizedError) Error() string { return cpErr(e.cpBase) }

// ForbiddenError: 403 — the project may not perform this lifecycle action.
type ForbiddenError struct{ cpBase }

func (e *ForbiddenError) Error() string { return cpErr(e.cpBase) }

// NotFoundError: 404 — no such Computer sandbox.
type NotFoundError struct{ cpBase }

func (e *NotFoundError) Error() string { return cpErr(e.cpBase) }

// ConflictError: 409 — e.g. pausing an already-paused Computer.
type ConflictError struct{ cpBase }

func (e *ConflictError) Error() string { return cpErr(e.cpBase) }

// UnprocessableEntityError: 422 — semantically invalid create payload.
type UnprocessableEntityError struct{ cpBase }

func (e *UnprocessableEntityError) Error() string { return cpErr(e.cpBase) }

// ServerError: 5xx — control-plane internal failure.
type ServerError struct{ cpBase }

func (e *ServerError) Error() string { return cpErr(e.cpBase) }

// ErrCapacityExceeded is the errors.Is target for a create refused because the project is at
// its concurrent Computer limit (429 COMPUTER_CAPACITY_EXCEEDED). Nothing was provisioned; the
// SDK does not retry — capacity frees only when another of the project's Computers stops.
var ErrCapacityExceeded = errors.New("pinesandbox: project is at its concurrent Computer limit")

// CapacityExceededError: 429 COMPUTER_CAPACITY_EXCEEDED — errors.Is(err, ErrCapacityExceeded).
type CapacityExceededError struct{ cpBase }

func (e *CapacityExceededError) Error() string { return cpErr(e.cpBase) }

func (e *CapacityExceededError) Is(target error) bool { return target == ErrCapacityExceeded }

// ErrCreateRateLimited is the errors.Is target for a create refused because the project has
// started as many new Computers in the last minute as it may (429 COMPUTER_CREATE_RATE_LIMITED).
// Nothing was provisioned; the SDK does not retry — the caller decides, after RetryAfter.
var ErrCreateRateLimited = errors.New("pinesandbox: project is at its per-minute Computer create limit")

// CreateRateLimitedError: 429 COMPUTER_CREATE_RATE_LIMITED — errors.Is(err, ErrCreateRateLimited).
type CreateRateLimitedError struct{ cpBase }

func (e *CreateRateLimitedError) Error() string { return cpErr(e.cpBase) }

func (e *CreateRateLimitedError) Is(target error) bool { return target == ErrCreateRateLimited }

// statusError maps a non-OK control-plane response to a typed error, mirroring the Ruby
// raise_for_status!. method/path/host and the request id (the body's, else the X-Request-Id
// header) stamp the resource spine (WHICH
// operation on WHICH host, plus the precision handle) so a create/get/destroy/pause/resume
// failure is self-describing in a generic handler.
func statusError(method, path, host string, resp *transport.Response) error {
	body := decodeAnswer(resp.Body)
	b := cpBase{
		Status:     resp.Status,
		Code:       body.Code,
		Msg:        body.message(resp.Status),
		Body:       string(resp.Body),
		Host:       host,
		Op:         transport.Operation(method, path),
		RequestID:  body.RequestID,
		RetryAfter: retryAfter(resp.Headers.Get("Retry-After")),
		Reason:     body.Reason,
	}
	if b.RequestID == "" {
		b.RequestID = resp.Headers.Get("X-Request-Id")
	}
	b.Retryable = problem.AnswerRetryable(body.Retryable, b.RetryAfter)
	status := resp.Status
	switch problem.HandledLifecycle(status, b.Code, body.Type) {
	case "SpendLimitReachedError":
		return &problem.SpendLimitReachedError{Status: status, Code: problem.SpendLimitReachedCode, Msg: b.Msg,
			Host: b.Host, Op: b.Op, RequestID: b.RequestID}
	case "CapacityExceededError":
		return &CapacityExceededError{b}
	case "CreateRateLimitedError":
		return &CreateRateLimitedError{b}
	}
	switch {
	case status == 400:
		return &BadRequestError{b}
	case status == 401:
		return &UnauthorizedError{b}
	case status == 403:
		return &ForbiddenError{b}
	case status == 404:
		return &NotFoundError{b}
	case status == 409 || status == 412:
		return &ConflictError{b}
	case status == 422:
		return &UnprocessableEntityError{b}
	case status >= 500 && status <= 599:
		return &ServerError{b}
	default:
		return &ControlPlaneError{b}
	}
}

// retryAfter parses the integer-seconds Retry-After the lifecycle server sends. An absent,
// non-positive, overflowing or otherwise malformed value (including the HTTP-date form) is 0.
func retryAfter(v string) time.Duration {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt64/int64(time.Second) {
		return 0
	}
	return time.Duration(n) * time.Second
}

// answer is the body of a lifecycle error: {code, message} from older servers, and an RFC
// 9457 problem that keeps code and message from newer ones. Every member is optional.
type answer struct {
	Code, Type, Message, Detail, Title, Error, Reason, RequestID string
	Retryable                                                    *bool // nil when absent or null
}

// decodeAnswer reads body's members one by one, so a member of another shape (an older
// server's 422 `detail` list) loses only itself. A body that isn't a JSON object (an HTML
// 502 from a load balancer) is an empty answer.
func decodeAnswer(body []byte) answer {
	var members map[string]json.RawMessage
	if json.Unmarshal(body, &members) != nil {
		return answer{}
	}
	text := func(name string) string {
		var s string
		_ = json.Unmarshal(members[name], &s)
		return s
	}
	a := answer{Code: text("code"), Type: text("type"), Message: text("message"), Detail: text("detail"),
		Title: text("title"), Error: text("error"), Reason: text("reason"), RequestID: text("request_id")}
	// Only a boolean is a judgment; null or another shape is as if the member were absent.
	var retryable *bool
	if json.Unmarshal(members["retryable"], &retryable) == nil {
		a.Retryable = retryable
	}
	return a
}

// message surfaces the problem's detail, else whichever older member is present, else a
// status line.
func (a answer) message(status int) string {
	for _, s := range []string{a.Detail, a.Message, a.Title, a.Error} {
		if s != "" {
			return s
		}
	}
	return fmt.Sprintf("control plane error (HTTP %d)", status)
}
