package httpclient

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hay-kot/appkit/retry"
)

// RetryOption configures [Retry].
type RetryOption func(*retryConfig)

type retryConfig struct {
	attempts      int
	backoff       retry.Backoff
	retryIf       func(*http.Response, error) bool
	nonIdempotent bool
	maxWait       time.Duration
	onRetry       func(attempt int, resp *http.Response, err error, wait time.Duration)
}

// RetryAttempts sets the total number of calls, including the first. The
// default is 3. A zero or negative n retries with no limit.
func RetryAttempts(n int) RetryOption {
	return func(c *retryConfig) { c.attempts = n }
}

// RetryBackoff sets the wait between attempts. The default is
// retry.Jitter(retry.Exponential(250ms, 10s)). A nil b keeps the default.
func RetryBackoff(b retry.Backoff) RetryOption {
	return func(c *retryConfig) {
		if b != nil {
			c.backoff = b
		}
	}
}

// RetryIf replaces the check that decides whether a result is worth a new
// attempt. resp is nil when err is not nil. The default retries every
// transport error, including a per-attempt timeout, and the statuses 429,
// 500, 502, 503, and 504. Retry never retries once the request context is
// done, whatever fn returns.
func RetryIf(fn func(resp *http.Response, err error) bool) RetryOption {
	return func(c *retryConfig) {
		if fn != nil {
			c.retryIf = fn
		}
	}
}

// RetryNonIdempotent lets [Retry] send POST, PATCH, and other
// non-idempotent requests again. Use it only when the server handles
// duplicates.
func RetryNonIdempotent() RetryOption {
	return func(c *retryConfig) { c.nonIdempotent = true }
}

// RetryOnRetry sets fn to run after a failed attempt that [Retry] will
// repeat, before the wait. attempt is the 1-based number of the failed
// attempt. resp is that attempt's response, or nil when err is the transport
// error; do not read or close resp. Use it to log or count retries.
func RetryOnRetry(fn func(attempt int, resp *http.Response, err error, wait time.Duration)) RetryOption {
	return func(c *retryConfig) { c.onRetry = fn }
}

// RetryMaxWait sets the longest Retry-After wait that [Retry] honors. The
// default is 10s. When a 429 or 503 response asks for a longer wait, Retry
// stops and returns that response, because a sooner attempt would likely
// fail the same way.
func RetryMaxWait(d time.Duration) RetryOption {
	return func(c *retryConfig) { c.maxWait = d }
}

// Retry returns a Middleware that sends a request again when it fails, with
// [retry.Do] and a backoff between attempts.
//
// By default it makes 3 attempts and retries only idempotent requests:
// GET, HEAD, OPTIONS, TRACE, PUT, DELETE, and any request with an
// Idempotency-Key header. A request with a body is retried only when it has
// GetBody, which [Client.NewRequest], the verb methods, and
// [Client.SendJSON] set for in-memory bodies. On a 429 or 503 response
// with a Retry-After header, the next attempt waits for that time in place
// of the backoff (see [RetryMaxWait]).
//
// Retry drains and closes each response it discards. Use [RetryOnRetry] to
// log retries. When the attempts run
// out, it returns the last response or error as is, so status checks stay in
// one place. When the request context ends during a wait, it returns the
// context error.
func Retry(opts ...RetryOption) Middleware {
	cfg := retryConfig{
		attempts: 3,
		backoff:  retry.Jitter(retry.Exponential(250*time.Millisecond, 10*time.Second)),
		retryIf:  defaultRetryIf,
		maxWait:  10 * time.Second,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			if !cfg.canRetry(req) {
				return next.Do(req)
			}
			return cfg.do(next, req)
		})
	}
}

func (cfg *retryConfig) canRetry(req *http.Request) bool {
	if hasBody(req) && req.GetBody == nil {
		return false
	}
	return cfg.nonIdempotent || isIdempotent(req)
}

func hasBody(req *http.Request) bool {
	return req.Body != nil && req.Body != http.NoBody
}

func isIdempotent(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodPut, http.MethodDelete:
		return true
	default:
		return hasHeader(req, "Idempotency-Key")
	}
}

// errRetryable marks an attempt that retry.Do should repeat.
var errRetryable = errors.New("httpclient: retryable response")

func (cfg *retryConfig) do(next Doer, req *http.Request) (*http.Response, error) {
	var (
		resp      *http.Response
		respErr   error
		lastErr   error
		rewindErr error
		hint      time.Duration
		calls     int
	)
	backoff := func(attempt int) time.Duration {
		if hint > 0 {
			return hint
		}
		return cfg.backoff(attempt)
	}

	err := retry.Do(req.Context(), func(context.Context) error {
		if resp != nil {
			drainClose(resp.Body)
			resp = nil
		}
		attempt, err := rewind(req, calls)
		calls++
		if err != nil {
			rewindErr = err
			lastErr = retry.Permanent(err)
			return lastErr
		}
		resp, respErr = next.Do(attempt) //nolint:bodyclose // closed on the next attempt or returned to the caller
		lastErr = nil
		if !cfg.retryIf(resp, respErr) {
			return nil
		}
		hint = 0
		if resp != nil && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) {
			if d, ok := RetryAfter(resp); ok {
				if d > cfg.maxWait {
					return nil
				}
				hint = d
			}
		}
		lastErr = errRetryable
		return lastErr
	}, cfg.doOptions(backoff, &resp, &respErr)...)

	if rewindErr != nil {
		return nil, rewindErr
	}
	// retry.Do returns fn's own error when the attempts run out, so any other
	// error means the context ended during a wait. Identity, not errors.Is:
	// that error also wraps lastErr.
	if err != nil && err != lastErr { //nolint:errorlint // identity check on purpose
		if resp != nil {
			drainClose(resp.Body)
		}
		return nil, err
	}
	return resp, respErr
}

func (cfg *retryConfig) doOptions(backoff retry.Backoff, resp **http.Response, respErr *error) []retry.Option {
	opts := []retry.Option{retry.WithAttempts(cfg.attempts), retry.WithBackoff(backoff)}
	if cfg.onRetry != nil {
		opts = append(opts, retry.WithOnRetry(func(attempt int, _ error, wait time.Duration) {
			cfg.onRetry(attempt, *resp, *respErr, wait)
		}))
	}
	return opts
}

// rewind returns the request for attempt number calls (0 is the first).
// Later attempts get a clone with a fresh body from GetBody.
func rewind(req *http.Request, calls int) (*http.Request, error) {
	if calls == 0 {
		return req, nil
	}
	r := req.Clone(req.Context())
	if hasBody(req) {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		r.Body = body
	}
	return r, nil
}

// defaultRetryIf retries every transport error. A per-attempt deadline, such
// as one from [Timeout] under Retry, is worth a new attempt; the end of the
// caller's own context needs no check here, because retry.Do stops when it
// is done.
func defaultRetryIf(resp *http.Response, err error) bool {
	if err != nil {
		return true
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

// RetryAfter returns the wait that resp's Retry-After header asks for, as
// either delay-seconds or an HTTP date. A date in the past gives 0. ok is
// false when the header is missing or does not parse.
func RetryAfter(resp *http.Response) (time.Duration, bool) {
	v := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs < 0 {
			return 0, false
		}
		if secs > int64(math.MaxInt64/time.Second) {
			return math.MaxInt64, true
		}
		return time.Duration(secs) * time.Second, true
	}
	t, err := http.ParseTime(v)
	if err != nil {
		return 0, false
	}
	return max(time.Until(t), 0), true
}
