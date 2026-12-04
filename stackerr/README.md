# stackerr

```go
import "github.com/hay-kot/appkit/stackerr"
```

stackerr records the file, line and function where you create or wrap an error. `Error()` still returns only your message, so the text is safe to compare and print. The locations stay hidden until you ask for them with `TraceString`, `TraceData` or `MarshalStack`. Traceable errors implement `Unwrap`, so `errors.Is` and `errors.As` work as usual. Stdlib only.

Runnable versions of the snippets here are in [`example_test.go`](./example_test.go) and [`example_more_test.go`](./example_more_test.go).

## Quick start

Wrap an error where it happens. Print the trace where you log it.

```go
func (s *Store) Save(ctx context.Context, u User) error {
	if err := s.db.Insert(ctx, u); err != nil {
		return stackerr.Wrapf(err, "save user %s", u.ID) // nil-safe: returns nil if err is nil
	}
	return nil
}

func main() {
	stackerr.OverrideCleaner = stackerr.RelativeCleaner() // once, at startup

	if err := run(); err != nil {
		log.Println(err)                      // "save user 42" - message only
		log.Println(stackerr.TraceString(err)) // every frame with file, line and function
		os.Exit(1)
	}
}
```

Use the returned error like any other. `errors.Is(err, sql.ErrNoRows)` still works through the wrapper.

## Creating and wrapping

| Function | Result |
| --- | --- |
| `New(msg, args...)` | New traceable error. `msg` is a `fmt.Sprintf` format. Never nil. |
| `Wrap(err)` | Traceable error with the message `err.Error()` and `err` as the cause. Returns nil if `err` is nil. |
| `Wrapf(err, msg, args...)` | Same, with your own formatted message. The cause's text is not added. Returns nil if `err` is nil. |
| `IsTraceable(err)` | True if `err` or any error in its chain (joined errors included) is traceable. False for nil. |
| `Trace`, `TraceWrap` | Deprecated aliases of `New` and `Wrapf`, kept for httpkit/errtrace users. |

The recorded location is the caller of `New`, `Wrap` or `Wrapf`, not stackerr itself.

`Wrapf` does not append the cause to your message. Write `stackerr.Wrapf(err, "save user: %v", err)` if you want the text in `Error()`. The cause is still in the chain either way.

## Annotate

`Annotate` and `Annotatef` are lighter. They return a plain `fmt.Errorf` error, not a traceable one, with the prefix `file:line Func: ` in the message. Use them in library code where you want the location in the text and no trace.

```go
err := stackerr.Annotatef("create user: %w", errors.New("duplicate key"))
// users.go:50 CreateUser: create user: duplicate key
```

| Function | Result |
| --- | --- |
| `Annotate(s)` | Like `errors.New`. `s` is used as-is, so `%` is safe. Never nil, even for `""`. |
| `Annotatef(s, args...)` | Like `fmt.Errorf`, so `%w` works. Returns nil only when `s` is `""`. |

`IsTraceable` is false for annotated errors, and `TraceString` prints them as plain errors.

## Reading a trace

`TraceString(err)` returns a multi-line string for the whole chain, colored with ANSI escapes. A traceable entry looks like this (without the colors):

```text
trace error: save user 42
    internal/store.go:31
        github.com/acme/app/internal.(*Store).Save() -> insert: duplicate key
```

The text after `->` is the cause. A plain cause that directly follows a traceable error prints only there. A plain error anywhere else in the chain prints as `error:` followed by the text on the next line. `TraceString(nil)` returns an empty string.

`TraceData(err)` returns a `*StackTraceData` for the first traceable error in the chain, or an error if there is none.

```go
type StackTraceData struct {
	Message, File, Function string
	Line  int
	Cause error // nil for errors made by New
}
```

`data.Loc()` formats it as `file:line function`. `Function` is the full runtime name, such as `github.com/acme/app/internal.(*Store).Save`. The `Annotate` prefix uses the short name instead (`Save`).

`MarshalStack(err)` returns the chain as a slice of `{error, source, line, func}` frames, one per error. Traceable errors fill every field. Plain errors fill only `error`. The value marshals to JSON. Set it as the zerolog stack marshaler:

```go
zerolog.ErrorStackMarshaler = stackerr.MarshalStack
log.Error().Stack().Err(err).Msg("request failed")
```

stackerr does not implement `fmt.Formatter`. `%v`, `%s` and `%+v` all print the message only. Call `TraceString` for the trace.

## Logging with slog

Traceable errors implement `slog.LogValuer`. `slog.Any("error", err)` logs a group with two keys: `msg` is the error message and `stack` is the frames from `MarshalStack`. Every slog handler resolves `LogValuer`, and so does `zerolog.NewSlogHandler`, so you need no handler code.

```go
logger.Error("request failed", slog.Any("error", err))
```

The group applies only when the logged error is traceable at the top of the chain. If `fmt.Errorf("handler: %w", err)` wraps a traceable error, slog logs the plain text `handler: ...` with no stack. Wrap with `stackerr.Wrapf` at the top if you want the stack. Code that logged traceable errors as strings now gets a group instead.

## Joined errors

`TraceString` and `MarshalStack` walk the whole error tree depth-first. That includes every error inside `errors.Join` and inside `fmt.Errorf` with more than one `%w`. Each traceable branch gets its own entry. `IsTraceable`, `TraceData` and `errors.As` also search the joined branches, and `TraceData` returns the first traceable error it finds in that order.

```go
err := errors.Join(
	stackerr.New("first failure"),
	stackerr.Wrapf(errors.New("disk full"), "second failure"),
)
fmt.Print(stackerr.TraceString(err)) // two "trace error:" entries
```

## Gotchas

- `Error()` has no location. Log `TraceString(err)` or use slog to see it.
- `New`, `Wrapf` and `Annotatef` treat the message as a format string. Pass user text as an argument (`New("%s", s)`), not as the format. `Wrap` and `Annotate` are safe.
- `Wrapf` hides the cause's text in `Error()`. The cause is reachable through `Unwrap`.
- Wrap once per layer where you add context. Each `Wrap` adds a frame, and `TraceString` prints the cause text again after each one.
- Traces are for developers. Do not return them to end users.
- `OverrideCleaner` is read without a lock. Set it once at startup, before any goroutine creates errors. The default (nil) keeps the full absolute path.
- `RelativeCleaner()` reads the working directory when you call it, not when an error is created. Paths outside it come back unchanged.
- The cleaner runs when the error is created. Changing it later does not rewrite existing errors.
- `Annotatef("")` returns nil. `Annotate("")` does not.

## API

```go
func New(msg string, args ...any) error
func Wrap(err error) error
func Wrapf(err error, msg string, args ...any) error
func IsTraceable(err error) bool

func Annotate(s string) error
func Annotatef(s string, args ...any) error

func TraceString(err error) string
func TraceData(err error) (*StackTraceData, error)
func MarshalStack(err error) any

type StackTraceData struct {
	Message  string
	File     string
	Function string
	Line     int
	Cause    error
}
func (s *StackTraceData) Loc() string

var OverrideCleaner func(path string) string
func RelativeCleaner() func(path string) string

// Deprecated: use New and Wrapf.
func Trace(msg string, args ...any) error
func TraceWrap(err error, msg string, args ...any) error
```
