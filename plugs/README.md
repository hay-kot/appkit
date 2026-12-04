# plugs

```go
import "github.com/hay-kot/appkit/plugs"
```

plugs runs a group of long-running components (an HTTP server, a queue worker, a metrics loop) side by side and shuts them down together. A `Manager` starts every plugin in its own goroutine, turns panics into errors, optionally retries failures, and stops everything on a signal, a cancelled context, a `Shutdown` call or the first plugin failure.

Runnable versions of every snippet here are in [`example_test.go`](./example_test.go).

## Quick start

```go
func main() {
	mgr := plugs.New(
		plugs.WithTimeout(10*time.Second), // how long to wait for plugins after shutdown starts
		plugs.WithMaxAttempts(3),          // retry a failing plugin twice
	)

	mgr.AddFunc("http", func(ctx context.Context) error {
		srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}

		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
		}()

		// Serve returns http.ErrServerClosed after Shutdown. The manager would
		// report it as a failure, so the plugin filters it.
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})

	mgr.AddFunc("worker", func(ctx context.Context) error {
		for {
			select {
			case <-ctx.Done():
				return nil
			case job := <-jobs:
				process(job)
			}
		}
	})

	// SIGINT and SIGTERM cancel the context that Start gives to the plugins.
	if err := mgr.Start(context.Background()); err != nil {
		log.Fatal(err)
	}
}
```

`Start` blocks until every plugin has exited. It returns `nil` after a clean shutdown.

## Options

| Option | Default | Effect |
| --- | --- | --- |
| `WithSignals(sigs...)` | `os.Interrupt`, `syscall.SIGTERM` | OS signals that start shutdown. With no arguments, signal handling is off |
| `WithTimeout(d)` | `5s` | How long `Start` waits for plugins to exit after shutdown starts. `d <= 0` waits with no limit |
| `WithLogger(l)` | `Nop()` | Receives the shutdown and retry messages. A nil `l` keeps `Nop()` |
| `WithMaxAttempts(n)` | `1` | Total runs of a failing plugin, so `1` means no retry. `n <= 0` counts as `1` |
| `WithBackoff(fn)` | `DefaultBackoff` | Wait between attempts. A nil `fn` keeps `DefaultBackoff` |

`Logger` has `Debug`, `Info`, `Warn` and `Error` methods that take a message and slog-style key-value pairs. `*slog.Logger` has a different signature, so wrap it in a small adapter.

## The plugin contract

```go
type Plugin interface {
	Name() string                    // used in logs and error messages
	Start(ctx context.Context) error // block until ctx is done, then clean up
}
```

`PluginFunc(name, fn)` and `Manager.AddFunc(name, fn)` wrap a plain function. Implement the interface yourself when a plugin has state.

- `Start` blocks. When `ctx` is done, release resources and return.
- Startup order is not defined. Do the wiring in the constructor and use `Start` only for the main loop. State that other plugins use must be safe to touch before `Start` blocks.
- A plugin that returns `nil` before `ctx` is done is finished. The manager does not restart it and does not stop the others.
- A plugin that returns an error while `ctx` is live stops the whole manager: the manager cancels `ctx` for every plugin and reports the error from `Start`.
- Add plugins before `Start`. `Start` takes a copy of the list when it runs.

## Shutdown and errors

Shutdown starts on the first of: the context passed to `Start` is cancelled, a configured signal arrives, `Manager.Shutdown()` is called, or a plugin fails. After that, each plugin's return value is judged by one rule:

- `nil` is clean.
- An error that matches `ctx.Err()` is clean, wrapped or not (`errors.Is`). This covers `context.Canceled` and `context.DeadlineExceeded`.
- Any other error is a failure. `Start` reports it, and the manager does not retry it.

The rule is the same for every `WithMaxAttempts` value. In particular, sentinels such as `http.ErrServerClosed` are failures, so the plugin must filter them.

The rule compares against the manager's context, not against any context. A plugin that returns `context.Canceled` from its own child context while the manager is live is a failure.

`Start` returns:

- `nil` for a clean shutdown.
- `ErrManagerAlreadyStarted` when an earlier run is still active.
- A `*PluginErrors` that holds one error per failed plugin. Use `errors.Is` and `errors.As` on it, since it unwraps to the individual errors. Each plugin error reads `plugin "name": ...`.
- A panic in a plugin becomes a `*PanicError` with the plugin `Name` and the recovered `Value`.

### Shutdown timeout

After shutdown starts, `Start` waits up to `WithTimeout` for the plugins. If time runs out, it logs a warning and adds `context.DeadlineExceeded` to the `PluginErrors`. `WithTimeout(0)` or a negative value is not "return at once": it waits with no limit. Pass a small positive duration if you want a short limit.

A timeout does not stop the plugins. The run stays active until they all exit, so `Start` returns `ErrManagerAlreadyStarted` until then. Errors from plugins that finish after `Start` has returned are dropped.

### Reuse

A `Manager` can run again after `Start` returns, as long as the earlier run has ended. `Shutdown` before `Start`, after `Start` has returned, or twice in one run does nothing.

## Retry and backoff

plugs uses the appkit [`retry`](../retry/README.md) package. With `WithMaxAttempts(n)` for `n > 1`, a plugin that fails while the manager is live runs again after the backoff, up to `n` total runs. Panics count as failures. Each retry logs a warning through the logger.

- `DefaultBackoff` is exponential: 100ms, 200ms, 400ms and so on, capped at 5s. It has no jitter.
- `BackoffFunc` is an alias for `retry.Backoff`, so `retry.Constant`, `retry.Exponential` and `retry.Jitter` all work: `plugs.WithBackoff(retry.Jitter(plugs.DefaultBackoff))`.
- Wrap an error in `retry.Permanent(err)` to stop retries at once. The `Start` error still matches `err`.
- An error returned after the manager context is done is never retried (see the shutdown rule).
- If shutdown starts while the manager waits between attempts, the retries stop and the plugin counts as clean. Its last error is not reported.
- If the last attempt fails, that error is reported.

## Gotchas

- Filter `http.ErrServerClosed` and any similar sentinel in the plugin. Without it, a normal shutdown makes `Start` return an error.
- `Start` handles signals by itself. Do not wrap the context with `signal.NotifyContext` as well. Use `WithSignals()` with no arguments if another part of the program owns signal handling.
- `WithSignals()` with no arguments turns signal handling off. It does not mean "all signals".
- A plugin that ignores `ctx` makes `Start` wait for the full timeout, or forever with `WithTimeout(0)`.
- One failing plugin stops every other plugin. The manager has no "optional plugin" mode. Return `nil` from a plugin you want to fail quietly.
- A plugin that returns `nil` early is not restarted, even with `WithMaxAttempts`. Retries apply to errors only.
- After a shutdown timeout, do not call `Start` again at once. Wait for the old plugins to exit, or handle `ErrManagerAlreadyStarted`.
- The `Logger` interface here is not `*slog.Logger`. Adapt it.

## API

```go
type Plugin interface {
	Name() string
	Start(ctx context.Context) error
}
func PluginFunc(name string, start func(ctx context.Context) error) Plugin

type Manager struct{ /* unexported */ }
func New(opts ...Option) *Manager
func (m *Manager) Add(p ...Plugin)                                      // before Start
func (m *Manager) AddFunc(name string, start func(ctx context.Context) error)
func (m *Manager) Start(ctx context.Context) error                      // blocks until all plugins exit
func (m *Manager) Shutdown()                                            // idempotent, no-op when not running

type Option func(*managerOpts)
func WithSignals(sigs ...os.Signal) Option
func WithTimeout(d time.Duration) Option
func WithLogger(l Logger) Option
func WithMaxAttempts(n int) Option
func WithBackoff(fn BackoffFunc) Option

type BackoffFunc = retry.Backoff                // func(attempt int) time.Duration
func DefaultBackoff(attempt int) time.Duration  // exponential, 100ms to 5s

type Logger interface {
	Debug(msg string, kv ...any)
	Info(msg string, kv ...any)
	Warn(msg string, kv ...any)
	Error(msg string, kv ...any)
}
func Nop() Logger                               // discards everything

var ErrManagerAlreadyStarted error

type PluginErrors struct{ Errors []error }      // unwraps to Errors
type PanicError struct {
	Name  string
	Value any
}
```
