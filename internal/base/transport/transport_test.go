package transport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.pinesandbox.io/computer/internal/base/problem"
)

func clientFor(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	u := strings.TrimPrefix(srv.URL, "http://")
	return New("http", u)
}

// Keep the port reserved for the whole request/retry sequence. Closing a
// listener first lets a concurrent test reuse its port and return a valid HTTP
// response, turning an intended transport fault into an intermittent success.
func disconnectingServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestDo_AuthHeaderAndBody: the token rides Authorization: Bearer (never the URL, never
// the legacy X-Pine-Auth); 2xx body returns.
func TestDo_AuthHeaderAndBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer ct_abc" {
			t.Errorf("Authorization = %q, want Bearer ct_abc", got)
		}
		if _, ok := r.Header["X-Pine-Auth"]; ok {
			t.Errorf("X-Pine-Auth must not be sent")
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	resp, err := clientFor(t, srv).Do(context.Background(), "GET", "/health", Request{Token: "ct_abc"})
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	if string(resp.Body) != `{"ok":true}` || resp.Status != 200 {
		t.Errorf("resp = %+v", resp)
	}
}

// TestDo_OmitsAuthWhenEmpty: token "" sends no Authorization (bind-pubkey/bind are token-less).
func TestDo_OmitsAuthWhenEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok {
			t.Errorf("Authorization must be absent for a token-less call")
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	if _, err := clientFor(t, srv).Do(context.Background(), "GET", "/v1/coord/bind-pubkey", Request{}); err != nil {
		t.Fatalf("Do: %v", err)
	}
}

// TestDo_Non2xxToTypedAPIError: a problem+json non-2xx → *problem.APIError with the
// type/status/request-id, retryable from the wire.
func TestDo_Non2xxToTypedAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"type":"/errors/session-busy","status":409,"detail":"busy","request_id":"rid-1","retryable":true}`))
	}))
	defer srv.Close()

	_, err := clientFor(t, srv).Do(context.Background(), "POST", "/v2/sessions/x/agent/run", Request{Token: "ct_x"})
	var ae *problem.APIError
	if !errors.As(err, &ae) {
		t.Fatalf("want *problem.APIError, got %T: %v", err, err)
	}
	if ae.Status != 409 || ae.ProblemType != "/errors/session-busy" || ae.RequestID != "rid-1" || !ae.Retryable {
		t.Errorf("decoded %+v", ae)
	}
}

// TestDoRaw_ReturnsNon2xxAsResponse: DoRaw never converts a non-2xx to an error — it hands
// back the raw Response so a caller with a non-RFC-9457 error contract (the control plane's
// {code,message}) can parse the body itself. Only transport faults error.
func TestDoRaw_ReturnsNon2xxAsResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"code":"not_found","message":"sandbox gone"}`))
	}))
	defer srv.Close()

	resp, err := clientFor(t, srv).DoRaw(context.Background(), "GET", "/sandboxes/x", Request{Headers: map[string]string{"Authorization": "Bearer jws"}})
	if err != nil {
		t.Fatalf("DoRaw returned an error for a 404: %v", err)
	}
	if resp.Status != 404 {
		t.Errorf("Status = %d, want 404", resp.Status)
	}
	if !strings.Contains(string(resp.Body), "sandbox gone") {
		t.Errorf("body = %q, want it preserved", resp.Body)
	}
}

// TestDoRaw_TransportFaultStillErrors: a real transport fault is still a typed error.
func TestDoRaw_TransportFaultStillErrors(t *testing.T) {
	srv := disconnectingServer(t)
	_, err := clientFor(t, srv).DoRaw(context.Background(), "GET", "/x", Request{})
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConnectionError, got %T: %v", err, err)
	}
}

// TestStream_LiveBodyAndHeaders: Stream returns the live, unbuffered body + status +
// headers for any status; the caller reads + closes it. Sends the bearer + extra headers.
func TestStream_LiveBodyAndHeaders(t *testing.T) {
	var gotAuth, gotLEI string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotLEI = r.Header.Get("Last-Event-ID")
		w.Header().Set("X-Computer-Spec-Version", "1")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("data: hello\n\n"))
	}))
	defer srv.Close()

	sr, err := clientFor(t, srv).Stream(context.Background(), "GET", "/v2/sessions/s/agent/events",
		Request{Token: "ps_x", Accept: "text/event-stream", Headers: map[string]string{"Last-Event-ID": "7"}})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	defer sr.Body.Close()
	if sr.Status != 200 || sr.Headers.Get("X-Computer-Spec-Version") != "1" {
		t.Errorf("status/headers = %d %v", sr.Status, sr.Headers.Get("X-Computer-Spec-Version"))
	}
	if gotAuth != "Bearer ps_x" || gotLEI != "7" {
		t.Errorf("auth=%q lei=%q", gotAuth, gotLEI)
	}
	b, _ := io.ReadAll(sr.Body)
	if string(b) != "data: hello\n\n" {
		t.Errorf("body = %q", b)
	}
}

// TestStream_TransportFault: a dropped connection is a typed ConnectionError.
func TestStream_TransportFault(t *testing.T) {
	srv := disconnectingServer(t)
	_, err := clientFor(t, srv).Stream(context.Background(), "GET", "/x", Request{})
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConnectionError, got %T: %v", err, err)
	}
}

// TestDo_TimeoutStatusIsAnAnswer: a 408 or 504 is an answer, not a transport timeout. It
// is a *problem.APIError that keeps its Retry-After and problem fields and is judged by
// Portal's rule, as every other answer: the body's retryable, else a positive Retry-After.
func TestDo_TimeoutStatusIsAnAnswer(t *testing.T) {
	cases := []struct {
		status           int
		body, retryAfter string
		want             bool
	}{
		{http.StatusGatewayTimeout, `<html>504 Gateway Timeout</html>`, "", false},
		{http.StatusGatewayTimeout, `<html>504 Gateway Timeout</html>`, "5", true},
		{http.StatusRequestTimeout, `{"type":"urn:pinesandbox:problem:request-timeout","status":408,"retryable":true}`, "", true},
		{http.StatusGatewayTimeout, `{"type":"urn:pinesandbox:problem:upstream-timeout","status":504,"retryable":false}`, "5", false},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Request-Id", "rid")
			if tc.retryAfter != "" {
				w.Header().Set("Retry-After", tc.retryAfter)
			}
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := clientFor(t, srv).Do(context.Background(), "GET", "/x", Request{})
		srv.Close()
		var te *TimeoutError
		var ae *problem.APIError
		if errors.As(err, &te) || !errors.As(err, &ae) {
			t.Fatalf("%d %s: err = %T (%v), want *problem.APIError", tc.status, tc.body, err, err)
		}
		if ae.Status != tc.status || ae.Retryable != tc.want || ae.RequestID != "rid" ||
			(tc.retryAfter == "5") != (ae.RetryAfter == 5*time.Second) {
			t.Errorf("%d %s (Retry-After %q): %+v, want Retryable %v", tc.status, tc.body, tc.retryAfter, ae, tc.want)
		}
	}
}

// TestDo_RequestIDFromHeader: when the body omits request_id, the X-Request-Id header is
// the fallback (every response carries it — 0C).
func TestDo_RequestIDFromHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "hdr-rid")
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"type":"/errors/session-not-found","status":404}`))
	}))
	defer srv.Close()
	_, err := clientFor(t, srv).Do(context.Background(), "GET", "/x", Request{})
	var ae *problem.APIError
	if !errors.As(err, &ae) || ae.RequestID != "hdr-rid" {
		t.Fatalf("RequestID from header: %v", err)
	}
}

// TestDo_ConnectionFault: a dropped connection → *ConnectionError, not a raw net error.
func TestDo_ConnectionFault(t *testing.T) {
	srv := disconnectingServer(t)
	c := clientFor(t, srv)
	_, err := c.Do(context.Background(), "GET", "/x", Request{})
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConnectionError, got %T: %v", err, err)
	}
}

// TestDo_Timeout: a slow server + a short context deadline → *TimeoutError.
func TestDo_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // hang until the client gives up
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := clientFor(t, srv).Do(ctx, "GET", "/x", Request{})
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("want *TimeoutError, got %T: %v", err, err)
	}
}

// TestDo_ContextDeadlineOverridesFallback: the unary fallback is a default for
// deadline-less callers, NOT a hard cap — a caller passing a longer deadline gets it, so a
// slow call (e.g. cold provisioning) is bounded by the caller's budget, not clipped to 30s.
func TestDo_ContextDeadlineOverridesFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(200 * time.Millisecond): // slower than the fallback below
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{}`))
		case <-r.Context().Done(): // let the client's timeout cancel us promptly
		}
	}))
	defer srv.Close()
	c := New("http", strings.TrimPrefix(srv.URL, "http://"), WithUnaryTimeout(30*time.Millisecond))

	// A caller's generous 5s deadline is honored past the 30ms fallback → the 200ms call succeeds.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Do(ctx, "GET", "/x", Request{}); err != nil {
		t.Fatalf("caller's 5s deadline should be honored past the 30ms fallback, got: %T %v", err, err)
	}

	// A deadline-less caller falls back to 30ms → the 200ms call times out.
	var te *TimeoutError
	if _, err := c.Do(context.Background(), "GET", "/x", Request{}); !errors.As(err, &te) {
		t.Fatalf("deadline-less caller should hit the 30ms fallback → *TimeoutError, got: %T %v", err, err)
	}
}

// ---- transient-retry (Phase-C parity) ----

// rtFunc adapts a function to an http.RoundTripper so a test can fail N sends then succeed.
type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// retryClient runs rt with a zero backoff so the test never actually sleeps between retries.
func retryClient(rt http.RoundTripper) *Client {
	return New("http", "h",
		WithHTTPClient(&http.Client{Transport: rt}),
		WithRetry(3, func(int) time.Duration { return 0 }),
	)
}

func okJSON(req *http.Request) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: http.Header{}, Request: req}
}

// TestRetry_IdempotentGETRetries: a GET retries automatically on a transient fault.
func TestRetry_IdempotentGETRetries(t *testing.T) {
	var n int
	c := retryClient(rtFunc(func(r *http.Request) (*http.Response, error) {
		n++
		if n == 1 {
			return nil, io.ErrUnexpectedEOF // → *ConnectionError
		}
		return okJSON(r), nil
	}))
	resp, err := c.Do(context.Background(), "GET", "/x", Request{})
	if err != nil || resp.Status != 200 {
		t.Fatalf("GET should retry then succeed: %v", err)
	}
	if n != 2 {
		t.Errorf("sends = %d, want 2 (1 fault + 1 retry)", n)
	}
}

// TestRetry_KeylessPOSTNotRetried: a POST without the opt-in is NOT retried (a reset may
// have applied server-side — no double-effect).
func TestRetry_KeylessPOSTNotRetried(t *testing.T) {
	var n int
	c := retryClient(rtFunc(func(*http.Request) (*http.Response, error) {
		n++
		return nil, io.ErrUnexpectedEOF
	}))
	_, err := c.Do(context.Background(), "POST", "/x", Request{})
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConnectionError, got %T", err)
	}
	if n != 1 {
		t.Errorf("keyless POST sends = %d, want 1 (not retried)", n)
	}
}

// TestRetry_OptInPOSTRetries: a POST that opts in (idempotent mint / keyed create) retries.
func TestRetry_OptInPOSTRetries(t *testing.T) {
	var n int
	c := retryClient(rtFunc(func(r *http.Request) (*http.Response, error) {
		n++
		if n < 3 {
			return nil, io.ErrUnexpectedEOF
		}
		return okJSON(r), nil
	}))
	resp, err := c.Do(context.Background(), "POST", "/x", Request{RetryOnTransient: true})
	if err != nil || resp.Status != 200 {
		t.Fatalf("opt-in POST should retry: %v", err)
	}
	if n != 3 {
		t.Errorf("sends = %d, want 3", n)
	}
}

// TestRetry_GivesUpAfterMax: a persistent transient fault exhausts the budget + surfaces.
func TestRetry_GivesUpAfterMax(t *testing.T) {
	var n int
	c := retryClient(rtFunc(func(*http.Request) (*http.Response, error) {
		n++
		return nil, io.ErrUnexpectedEOF
	}))
	_, err := c.Do(context.Background(), "GET", "/x", Request{})
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConnectionError after giving up, got %T", err)
	}
	if n != 3 {
		t.Errorf("sends = %d, want 3 (the max budget)", n)
	}
}

// TestRetry_StatusErrorNotRetried: a non-2xx HTTP status is not a transport fault — it maps
// to *APIError on the first try, never retried.
func TestRetry_StatusErrorNotRetried(t *testing.T) {
	var n int
	c := retryClient(rtFunc(func(r *http.Request) (*http.Response, error) {
		n++
		resp := okJSON(r)
		resp.StatusCode = 500
		resp.Body = io.NopCloser(strings.NewReader(`{"type":"/e","status":500,"detail":"x"}`))
		resp.Header.Set("Content-Type", "application/problem+json")
		return resp, nil
	}))
	if _, err := c.Do(context.Background(), "GET", "/x", Request{}); err == nil {
		t.Fatal("want an error for a 500")
	}
	if n != 1 {
		t.Errorf("500 sends = %d, want 1 (a status is not a transport fault)", n)
	}
}

// TestRetry_StreamOpenRetries: a streaming GET open retries a pre-headers transient
// fault under the same budget as a unary GET (parity — a buffered read would have
// absorbed the blip via DoRaw, so the streaming counterpart must too).
func TestRetry_StreamOpenRetries(t *testing.T) {
	var n int
	c := retryClient(rtFunc(func(r *http.Request) (*http.Response, error) {
		n++
		if n == 1 {
			return nil, io.ErrUnexpectedEOF // → *ConnectionError
		}
		return okJSON(r), nil
	}))
	sr, err := c.StreamWithRetry(context.Background(), "GET", "/x", Request{})
	if err != nil || sr.Status != 200 {
		t.Fatalf("stream open should retry then succeed: %v", err)
	}
	b, rerr := io.ReadAll(sr.Body)
	_ = sr.Body.Close()
	if rerr != nil || string(b) != `{"ok":true}` {
		t.Fatalf("body = %q, %v", b, rerr)
	}
	if n != 2 {
		t.Errorf("sends = %d, want 2 (1 fault + 1 retry)", n)
	}
}

// TestRetry_PlainStreamStaysSingleShot: Stream must NOT retry — the SSE iterators own
// a cursor-resumed reconnect budget on top of it, and a retry loop underneath would
// silently compound the two budgets. Streaming callers without their own reconnect
// policy opt in via StreamWithRetry.
func TestRetry_PlainStreamStaysSingleShot(t *testing.T) {
	var n int
	c := retryClient(rtFunc(func(*http.Request) (*http.Response, error) {
		n++
		return nil, io.ErrUnexpectedEOF
	}))
	_, err := c.Stream(context.Background(), "GET", "/x", Request{})
	var ce *ConnectionError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConnectionError, got %T", err)
	}
	if n != 1 {
		t.Errorf("sends = %d, want 1 (single-shot)", n)
	}
}

// recordingClock is a virtual clock: sleeps return at once and are recorded.
type recordingClock struct {
	jitter float64
	sleeps []time.Duration
}

func (c *recordingClock) Now() time.Time  { return time.Unix(1_760_000_000, 0) }
func (c *recordingClock) Jitter() float64 { return c.jitter }
func (c *recordingClock) Sleep(ctx context.Context, d time.Duration) error {
	c.sleeps = append(c.sleeps, d)
	return ctx.Err()
}

// TestRetry_SharedBackoff pins the shared transient policy: three sends, waits of
// 200ms·2^(n-1) plus the clock's jitter (up to 100ms), taken on the injected clock.
func TestRetry_SharedBackoff(t *testing.T) {
	for _, tc := range []struct {
		jitter float64
		want   []time.Duration
	}{
		{0, []time.Duration{200 * time.Millisecond, 400 * time.Millisecond}},
		{0.5, []time.Duration{250 * time.Millisecond, 450 * time.Millisecond}},
	} {
		clock := &recordingClock{jitter: tc.jitter}
		var sends int
		c := New("http", "h", WithClock(clock), WithHTTPClient(&http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
			sends++
			return nil, io.ErrUnexpectedEOF
		})}))
		_, err := c.Do(context.Background(), "GET", "/x", Request{})
		var ce *ConnectionError
		if !errors.As(err, &ce) {
			t.Fatalf("want *ConnectionError after the budget, got %T %v", err, err)
		}
		if sends != 3 || !reflect.DeepEqual(clock.sleeps, tc.want) {
			t.Errorf("jitter %v: sends=%d sleeps=%v, want 3 and %v", tc.jitter, sends, clock.sleeps, tc.want)
		}
	}
	c := New("http", "h", WithClock(&recordingClock{jitter: 0.99}))
	if got := c.transientBackoff(6); got != 2*time.Second {
		t.Errorf("backoff(6) = %v, want the 2s cap", got)
	}
}

// TestDo_RetryAfterOnAPIError: Do carries an integer Retry-After onto the APIError and
// ignores a malformed one.
func TestDo_RetryAfterOnAPIError(t *testing.T) {
	for header, want := range map[string]time.Duration{"3": 3 * time.Second, "": 0, "soon": 0, "-1": 0} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if header != "" {
				w.Header().Set("Retry-After", header)
			}
			w.WriteHeader(429)
		}))
		_, err := clientFor(t, srv).Do(context.Background(), "POST", "/v1/control-token", Request{})
		srv.Close()
		var ae *problem.APIError
		if !errors.As(err, &ae) || ae.RetryAfter != want {
			t.Errorf("Retry-After %q: got %v, want RetryAfter %v", header, err, want)
		}
	}
}

// TestBodyReader_StreamedAndSentOnce: a streamed body goes out with its declared length,
// and a request carrying one is never resent, even on a retry-eligible method, because
// the reader was consumed.
func TestBodyReader_StreamedAndSentOnce(t *testing.T) {
	var n int
	var got string
	var length int64
	c := retryClient(rtFunc(func(r *http.Request) (*http.Response, error) {
		n++
		b, _ := io.ReadAll(r.Body)
		got, length = string(b), r.ContentLength
		return nil, io.ErrUnexpectedEOF
	}))
	_, err := c.Stream(context.Background(), "PUT", "/upload?upload_id=u1", Request{
		BodyReader: strings.NewReader("hello"), ContentLength: 5, RetryOnTransient: true,
	})
	var ce *ConnectionError
	if !errors.As(err, &ce) || got != "hello" || length != 5 {
		t.Fatalf("err=%v body=%q length=%d, want a ConnectionError after sending the 5 bytes", err, got, length)
	}
	_, _ = c.DoRaw(context.Background(), "DELETE", "/x", Request{BodyReader: strings.NewReader("x"), ContentLength: 1})
	if n != 2 {
		t.Errorf("sends = %d, want each streamed-body request sent once", n)
	}
}

// TestOp_OverridesTheOperationInErrors: Request.Op replaces "<METHOD> <path>" on the
// fault and API errors, so a value in the path stays out of them.
func TestOp_OverridesTheOperationInErrors(t *testing.T) {
	const op = "GET /storage/v1/b/bkt/o/{object}"
	c := New("http", "h", WithRetry(1, nil), WithHTTPClient(&http.Client{Transport: rtFunc(func(*http.Request) (*http.Response, error) {
		return nil, io.ErrUnexpectedEOF
	})}))
	_, err := c.DoRaw(context.Background(), "GET", "/storage/v1/b/bkt/o/secret%2Fname", Request{Op: op})
	var ce *ConnectionError
	if !errors.As(err, &ce) || ce.Op != op || strings.Contains(err.Error(), "secret") {
		t.Fatalf("fault = %v, want op %q and no object name", err, op)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer srv.Close()
	_, err = clientFor(t, srv).Do(context.Background(), "GET", "/storage/v1/b/bkt/o/secret%2Fname", Request{Op: op})
	var ae *problem.APIError
	if !errors.As(err, &ae) || ae.Op != op {
		t.Fatalf("API error = %v, want op %q", err, op)
	}
}
