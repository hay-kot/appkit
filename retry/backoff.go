package retry

import (
	"math"
	"math/rand/v2"
	"time"
)

// Backoff returns the wait before the next attempt. attempt is 0 for the
// wait after the first failure, 1 after the second, and so on. A zero or
// negative result means no wait.
type Backoff func(attempt int) time.Duration

var defaultBackoff = Exponential(100*time.Millisecond, 5*time.Second)

// Exponential returns a Backoff that waits base, then doubles the wait for
// each attempt, up to maxWait. A zero or negative maxWait means no cap; the
// wait then stops growing at the largest time.Duration. A zero or negative
// base gives no wait. The result is deterministic: wrap it in [Jitter] to
// spread out callers that retry at the same time.
func Exponential(base, maxWait time.Duration) Backoff {
	limit := maxWait
	if limit <= 0 {
		limit = math.MaxInt64
	}
	return func(attempt int) time.Duration {
		if attempt < 0 || base <= 0 {
			return 0
		}
		d := min(base, limit)
		for range attempt {
			if d > limit/2 {
				return limit
			}
			d *= 2
		}
		return d
	}
}

// Constant returns a Backoff that always waits d.
func Constant(d time.Duration) Backoff {
	return func(int) time.Duration { return d }
}

// Jitter returns a Backoff that waits a random time between half and all of
// b's wait, so that callers that fail together do not retry together.
func Jitter(b Backoff) Backoff {
	return func(attempt int) time.Duration {
		d := b(attempt)
		if d <= 1 {
			return d
		}
		half := d / 2
		return half + rand.N(d-half+1) //nolint:gosec // timing jitter, not security
	}
}
