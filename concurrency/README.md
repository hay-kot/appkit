# concurrency

```go
import "github.com/hay-kot/appkit/concurrency"
```

concurrency runs bounded-parallel work with first-error-wins semantics. `ForEach` and `ForEachMergeResults` fan out over a known set of jobs and return when it is done. `Pool` is a long-lived worker pool with a bounded queue. Stdlib only.

Runnable versions of every snippet here are in [`example_test.go`](./example_test.go).

## Quick start

```go
// Fan out over indexes, at most 4 at a time.
err := concurrency.ForEach(ctx, len(urls), 4, func(ctx context.Context, i int) error {
	return fetch(ctx, urls[i])
})

// Fan out over a slice and merge the results.
pages, err := concurrency.ForEachMergeResults(ctx, ids, 4,
	func(ctx context.Context, id string) ([]Page, error) {
		return client.Pages(ctx, id)
	})

// Long-lived pool: 4 workers, room for 100 queued jobs.
pool := concurrency.NewPool(4, 100)
defer pool.Close()

err = pool.Submit(ctx, func(ctx context.Context) {
	// work; stop early when ctx is done
})
```

## ForEach

`ForEach(ctx, n, concurrency, fn)` calls `fn` for each index in `[0, n)` on at most `concurrency` goroutines.

- `concurrency <= 0` (or larger than `n`) runs one goroutine per job.
- `n <= 0` returns nil without calling `fn`.
- The first error from `fn` cancels the `ctx` passed to every worker. `ForEach` waits for all workers to return, then returns that first error. Later errors are dropped.
- Workers that return the cancellation error after that point are not counted as failures.
- If the parent `ctx` is cancelled before every job completes, `ForEach` returns `context.Cause(parentCtx)`.
- If the parent is cancelled after every job completed, it returns nil.
- No new job starts once `ctx` is cancelled. Jobs already running see the cancelled `ctx` and must check it to stop early.

## ForEachMergeResults

`ForEachMergeResults(ctx, jobs, concurrency, fn)` runs `fn` once per job through `ForEach` and appends every returned slice into one result.

- Results arrive in the order jobs finish, not in job order. Sort the result if you need a stable order.
- On error it returns `nil` and the error. Partial results are dropped.
- Empty `jobs` returns `nil, nil`.
- Cancellation and `concurrency` rules are the same as `ForEach`.

## Pool

`NewPool(workers, queueSize, opts...)` starts `workers` goroutines that read from a queue of capacity `queueSize`. Both must be greater than 0, or `NewPool` panics so a bad config fails at startup.

A `Job` is `func(ctx context.Context)`. The `ctx` is the pool's lifetime context, not the one you passed to `Submit`. It is cancelled when `Close` starts.

| Method | Behavior |
| --- | --- |
| `Submit(ctx, job)` | Blocks while the queue is full. Returns nil when queued, `ctx.Err()` if `ctx` is done first, `ErrPoolClosed` if the pool is closed or closing. |
| `TrySubmit(job)` | Never blocks. Returns false when the queue is full or the pool is closed. |
| `Close()` | Stops intake, cancels the job `ctx`, runs every job still in the queue, and waits for all workers to exit. Safe to call more than once. |

`WithPanicHandler(fn)` receives the value recovered from a panicking job. Without it, panics are recovered and dropped. Either way the worker keeps running.

Use `ForEach` instead of a pool for a one-shot fan-out over a known slice.

## Gotchas

- Do not call `Close` from inside a job. It waits for the worker running that job, so it never returns.
- Queued jobs still run after `Close`, with an already-cancelled `ctx`. A job that ignores `ctx` runs to the end.
- `Submit` returning nil means the job was queued, not that it ran.
- A job cannot report an error. Capture errors in the closure, or use `ForEach` when you need first-error semantics.
- `ForEach` returns only after every started worker returns. A `fn` that ignores `ctx` delays the return.

## API

```go
func ForEach(ctx context.Context, n int, concurrency int, fn func(ctx context.Context, idx int) error) error

func ForEachMergeResults[J any, R any](ctx context.Context, jobs []J, concurrency int,
	fn func(ctx context.Context, job J) ([]R, error)) ([]R, error)

var ErrPoolClosed error

type Job func(ctx context.Context)
type PoolOption func(*Pool)
type Pool struct{ /* unexported */ }

func NewPool(workers, queueSize int, opts ...PoolOption) *Pool
func WithPanicHandler(fn func(recovered any)) PoolOption
func (p *Pool) Submit(ctx context.Context, job Job) error
func (p *Pool) TrySubmit(job Job) bool
func (p *Pool) Close()
```
