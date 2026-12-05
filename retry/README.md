# retry

```go
import "github.com/hay-kot/appkit/retry"
```

retry calls a function until it succeeds. Between attempts it waits for a backoff duration, and the wait ends early when the context is done. Stdlib only.

Runnable versions of the snippets here are in [`example_test.go`](./example_test.go).

## Quick start

```go
err := retry.Do(ctx, func(ctx context.Context) error {
	return db.PingContext(ctx)
},
	retry.WithAttempts(5),
	retry.WithBackoff(retry.Jitter(retry.Exponential(200*time.Millisecond, 5*time.Second))),
	retry.WithOnRetry(func(attempt int, err error, wait time.Duration) {
		log.Warn("db not ready", "attempt", attempt, "wait", wait, "err", err)
	}),
)
```

With no options, `Do` makes 3 attempts and waits `Exponential(100ms, 5s)` between them.

## Options

| Option | Effect | Default |
| --- | --- | --- |
| `WithAttempts(n)` | Total calls to `fn`, including the first. `n <= 0` means no limit. | 3 |
| `WithBackoff(b)` | Wait between attempts. A nil `b` keeps the default. | `Exponential(100ms, 5s)` |
| `WithOnRetry(fn)` | Called after a failed attempt that `Do` will retry, before the wait. | none |

`WithOnRetry` gets the 1-based number of the failed attempt, the error, and the wait that follows. It is not called for the last attempt.

## Backoff

A `Backoff` is a `func(attempt int) time.Duration`. `attempt` is 0 for the wait after the first failure, 1 after the second, and so on. A zero or negative result means no wait. You can pass any function of that shape.

| Constructor | Wait |
| --- | --- |
| `Exponential(base, maxWait)` | `base`, `2*base`, `4*base`, ... capped at `maxWait`. `maxWait <= 0` means no cap, and the wait stops at the largest `time.Duration`. `base <= 0` gives no wait. |
| `Constant(d)` | `d` every time. |
| `Jitter(b)` | A random wait between half of `b`'s wait and all of it. Wrap another backoff with it. |

`Exponential` and `Constant` are deterministic. Wrap them in `Jitter` when many callers can fail at the same moment.

## What Do returns

`Do` always calls `fn` at least once, even when `ctx` is already done.

| Case | Result |
| --- | --- |
| `fn` returns nil | nil |
| `fn` returns an error that wraps a `Permanent` error | that error, as `fn` returned it, with no retry |
| `fn` fails after `ctx` is done | `fn`'s error, unchanged, with no retry |
| The attempts run out | the last error, unchanged |
| `ctx` is done during the wait | an error that wraps both `ctx.Err()` and the last error |

## Permanent errors

`Permanent(err)` marks `err` as not worth retrying. `Do` stops as soon as `fn` returns it, even if `fn` wrapped it with `fmt.Errorf("...: %w", ...)`. The marked error keeps `err`'s message and unwraps to `err`, so `errors.Is` and `errors.As` still work. `Permanent(nil)` returns nil.

## Gotchas

- `WithAttempts(0)` and negative values retry forever, they do not mean "no retries". Pair them with a context that has a deadline.
- `WithAttempts(1)` means one call and no retry.
- When the context ends during a wait, check with `errors.Is(err, context.Canceled)` or `context.DeadlineExceeded`. The result is a wrapped error, so `err == lastErr` fails in that case.
- When the context ends while `fn` runs, `Do` returns `fn`'s error as is. It does not add `ctx.Err()`. Pass `ctx` to your calls so they stop early.
- `Do` retries every error that is not `Permanent`. Mark errors that cannot succeed later, such as bad input or a 4xx response.
- `Exponential` caps each wait but not the total time. Bound the total with `context.WithTimeout`.
- `Jitter` never gives less than half of the wrapped wait.

## API

```go
func Do(ctx context.Context, fn func(ctx context.Context) error, opts ...Option) error

type Option func(*config)
func WithAttempts(n int) Option
func WithBackoff(b Backoff) Option
func WithOnRetry(fn func(attempt int, err error, wait time.Duration)) Option

func Permanent(err error) error

type Backoff func(attempt int) time.Duration
func Exponential(base, maxWait time.Duration) Backoff
func Constant(d time.Duration) Backoff
func Jitter(b Backoff) Backoff
```
