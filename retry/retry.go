// Package retry calls a function until it succeeds, with a context-aware wait
// between attempts.
package retry

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Do calls fn until it returns nil, and returns nil. fn receives ctx. Do
// always calls fn at least once, even when ctx is already done.
//
// Do stops and returns an error in these cases:
//   - fn returns an error that wraps [Permanent]: Do returns that error as fn
//     returned it.
//   - fn fails after ctx is done: Do returns fn's error unchanged, because
//     fn already saw the done ctx.
//   - The attempts run out: Do returns the last error unchanged.
//   - ctx is done during the wait between attempts: Do returns an error that
//     wraps both ctx.Err() and the last error.
//
// Defaults: 3 attempts, [Exponential](100ms, 5s) between them.
func Do(ctx context.Context, fn func(ctx context.Context) error, opts ...Option) error {
	cfg := config{attempts: 3, backoff: defaultBackoff}
	for _, opt := range opts {
		opt(&cfg)
	}

	for attempt := 1; ; attempt++ {
		err := fn(ctx)
		if err == nil {
			return nil
		}
		var perm *permanentError
		if errors.As(err, &perm) || ctx.Err() != nil {
			return err
		}
		if cfg.attempts > 0 && attempt >= cfg.attempts {
			return err
		}

		wait := cfg.backoff(attempt - 1)
		if cfg.onRetry != nil {
			cfg.onRetry(attempt, err, wait)
		}
		if !sleep(ctx, wait) {
			return fmt.Errorf("retry: %w after %d attempts: %w", ctx.Err(), attempt, err)
		}
	}
}

// Option configures [Do].
type Option func(*config)

type config struct {
	attempts int
	backoff  Backoff
	onRetry  func(attempt int, err error, wait time.Duration)
}

// WithAttempts sets the total number of calls to fn, including the first.
// A zero or negative n retries with no limit, until fn succeeds, fn returns a
// [Permanent] error, or ctx is done.
func WithAttempts(n int) Option {
	return func(c *config) { c.attempts = n }
}

// WithBackoff sets the wait between attempts. A nil b keeps the default.
func WithBackoff(b Backoff) Option {
	return func(c *config) {
		if b != nil {
			c.backoff = b
		}
	}
}

// WithOnRetry sets a function that Do calls after a failed attempt that it
// will retry, before the wait. attempt is the 1-based number of the failed
// attempt, and wait is the time Do will wait before the next one. Use it to
// log retries.
func WithOnRetry(fn func(attempt int, err error, wait time.Duration)) Option {
	return func(c *config) { c.onRetry = fn }
}

// Permanent marks err as not worth retrying: [Do] returns as soon as fn
// returns it, even when wrapped. The returned error has err's message and
// unwraps to err. Permanent(nil) returns nil.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// sleep waits for d or until ctx is done. It reports whether the full wait
// passed with ctx still live.
func sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
