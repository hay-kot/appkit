# httpclient

```go
import "github.com/hay-kot/appkit/httpclient"
```

httpclient wraps `net/http` for calling HTTP APIs. A `Client` joins request paths to a base URL, runs a middleware chain (auth, headers, retry, timeout, logging), and offers typed JSON calls that turn a non-2xx response into a `*StatusError` and decode the body with a size cap. Requests and responses stay the stdlib types, so you can drop to `Do`, `Get` and `Post` whenever the typed methods do not fit. `SafeTransport` blocks dials to private addresses for URLs that come from users. Needs Go 1.27, because `GetJSON` and `SendJSON` are generic methods.

Runnable versions of the snippets here are in [`example_test.go`](./example_test.go) and [`example_more_test.go`](./example_more_test.go). Test helpers are in [`httpclienttest`](./httpclienttest/README.md).

## Quick start

```go
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type APIError struct {
	StatusCode int
	Message    string
	cause      error
}

func (e *APIError) Error() string { return fmt.Sprintf("api: %d %s", e.StatusCode, e.Message) }
func (e *APIError) Unwrap() error { return e.cause }

c := httpclient.New("https://api.example.com",
	httpclient.WithMiddleware(
		httpclient.UserAgent("tally/1"),
		httpclient.BearerAuth(func() string { return os.Getenv("API_TOKEN") }),
		httpclient.Retry(),
	),
	httpclient.WithErrorFunc(func(se *httpclient.StatusError) error {
		return &APIError{StatusCode: se.StatusCode, Message: se.Message(), cause: se}
	}),
)

acc, err := c.GetJSON[Account](ctx, httpclient.Pathf("/api/v1/accounts/%s", id))
out, err := c.SendJSON[Account](ctx, http.MethodPut, httpclient.Pathf("/api/v1/accounts/%s", id), Account{Name: "Savings"})
_, err = c.SendJSON[httpclient.NoContent](ctx, http.MethodDelete, httpclient.Pathf("/api/v1/accounts/%s", id), nil)
if httpclient.IsStatus(err, http.StatusNotFound) {
	// handle a 404, also when WithErrorFunc wrapped it
}
```

Configure the client once and share it. It is safe for concurrent use after `New` returns.

## Construction and options

`New(baseURL, opts...)` returns a `*Client`.

| Option | Effect |
| --- | --- |
| `WithHTTPClient(hc)` | send with `hc`. The client uses it as is and never changes it. A nil `hc` keeps the default. |
| `WithMiddleware(mws...)` | append to the middleware chain. Several options add up, in the order given. |
| `WithErrorFunc(fn)` | map a `*StatusError` to your own error in `GetJSON` and `SendJSON`. |
| `WithMaxBodySize(n)` | largest success body that `GetJSON` and `SendJSON` decode. Default `DefaultMaxBodySize`. Zero or less removes the limit. |

Without `WithHTTPClient`, the client owns an `*http.Client` with a `DefaultTimeout` of 30 seconds and `http.DefaultTransport`. If you pass your own `*http.Client`, its timeout is yours to set: a zero `Timeout` means no limit. The timeout applies to each call into that `*http.Client`, so under `Retry` it is per attempt.

Query parameters on the base URL are added to every relative request. A parameter that the request path also sets keeps the path's value. A trailing `/` on the base is trimmed.

## Requests and Pathf

A path is joined to the base with exactly one `/`: base `https://h/api/` and path `/items` give `https://h/api/items`. A path that starts with `http://` or `https://` (any case) skips the base and goes to that URL. Use that rarely, and never for URLs from users unless the transport is a `SafeTransport`.

`Pathf` formats like `fmt.Sprintf` and escapes every string argument with `url.PathEscape` first, so an ID that holds `/` or `?` stays one path segment. This covers named string types such as `type UserID string`. Other types are formatted as they are.

```go
httpclient.Pathf("/repos/%s/issues/%d", "hay-kot/appkit", 3) // /repos/hay-kot%2Fappkit/issues/3
```

Always build a path from variable input with `Pathf`, not string concatenation.

The verb methods return the raw `*http.Response` and you close the body yourself:

```go
resp, err := c.Get(ctx, "/ping")
resp, err = c.Post(ctx, "/items", httpclient.JSONBody(item))
resp, err = c.Delete(ctx, "/items/1")
```

`Get`, `Post`, `Put`, `Patch` and `Delete` do not check the status. A 500 is a normal response with a nil error. Call `CheckStatus` or `DecodeJSON` on it, or use the typed methods.

`JSONBody(v)` marshals `v` into a `*bytes.Reader` for the body of `Post`, `Put` and `Patch`. It panics when `v` cannot be marshaled, and it sets no Content-Type. Add the `JSONContent` middleware, or use `SendJSON`, which sets it.

`NewRequest(ctx, method, path, body)` builds a request with the same joining, and `Do(req, mws...)` sends it through the chain. When the body is a `*bytes.Buffer`, `*bytes.Reader` or `*strings.Reader`, the request has `GetBody`, so `Retry` and redirects can send it again. Any other reader body is sent once and never retried.

## Typed JSON methods

```go
func (c *Client) GetJSON[Out any](ctx context.Context, path string, mws ...Middleware) (Out, error)
func (c *Client) SendJSON[Out any](ctx context.Context, method, path string, in any, mws ...Middleware) (Out, error)
```

Go 1.27 generic methods take the type argument after the method name: `c.GetJSON[Account](ctx, path)`. Both return the decoded `Out` or its zero value with an error.

What `SendJSON` sends depends on the type of `in`:

| `in` | Body | Content-Type |
| --- | --- | --- |
| `nil` | none | none |
| `url.Values` | the encoded form | `application/x-www-form-urlencoded` |
| `io.Reader` | the reader as is | none |
| anything else | `json.Marshal(in)` | `application/json` |

Neither method sets an `Accept` header. Add one with `Header("Accept", "application/json")` if the API needs it. A value that cannot be marshaled returns an error before any request is sent.

The result of a call:

- A non-2xx response gives a `*StatusError`, passed through the `WithErrorFunc` function if one is set.
- A 204 response, or an `Out` of `NoContent`, skips decoding and returns the zero `Out`. The body is drained and closed.
- A body over the limit gives a `*BodyTooLargeError`. The decoder does not return a cut-off prefix. Because the error comes from the decoder, its text reads `httpclient: decode response: httpclient: response body exceeds N bytes`. Use `errors.As` to match it.
- A malformed body gives an error that starts with `httpclient: decode response:`.
- A transport error keeps the secrets in the URL out of its text (see `RedactURL`).

The body limit is 10 MiB (`DefaultMaxBodySize`) unless `WithMaxBodySize` says otherwise. It applies to success bodies only. Error bodies are cut at 64 KiB for the `StatusError`.

`DecodeJSON[T](resp)` does the same decoding for a response you got from `Get` or `Do`. It closes the body, returns a `*StatusError` for a non-2xx response, and always uses `DefaultMaxBodySize`, not the client's limit. It does not run the `WithErrorFunc` function. A 204 response returns the zero `T`. Prefer the typed methods when you can.

Per-call middleware go last: `c.GetJSON[Account](ctx, path, httpclient.Header("X-Debug", "1"))`. See the ordering rules below.

## Errors

A non-2xx response becomes a `*StatusError`:

```go
type StatusError struct {
	Method     string
	URL        string // redacted with RedactURL
	StatusCode int
	Status     string // "404 Not Found"
	Header     http.Header
	Body       []byte // up to the first 64 KiB
}
```

`Error()` reads `httpclient: GET https://h/x: 404 Not Found: <message>`.

- `Message()` finds a short text in `Body`. For a JSON object it returns the first non-empty string among `message`, `error`, `error.message`, `detail` and `error_description`. For a body that starts with `[` or `<`, it returns `""`. For any other body it returns the first line, cut to 256 bytes. It returns `""` when it finds nothing.
- `DecodeBody(v)` unmarshals `Body` as JSON into `v`. Use it for an API's own error payload.
- `IsStatus(err, codes...)` reports whether `err` is or wraps a `*StatusError` with one of `codes`. With no codes, any `*StatusError` matches. It uses `errors.As`, so it sees through your own wrappers.
- `CheckStatus(resp)` returns nil for a 2xx response and leaves the body open. For any other status it reads up to 64 KiB of the body, closes it, and returns a `*StatusError`. Use it after `Get` or `Do`.

`WithErrorFunc(fn)` lets you return your own error type. It runs in `GetJSON` and `SendJSON` only. When `fn` returns nil, the call returns the original `*StatusError`. Wrap the `se` with `%w` (or implement `Unwrap`) so `IsStatus` and `errors.As` keep working:

```go
httpclient.WithErrorFunc(func(se *httpclient.StatusError) error {
	if se.StatusCode == http.StatusNotFound {
		return fmt.Errorf("account: %w", se)
	}
	return nil // keep the *StatusError
})
```

`*BodyTooLargeError` has one field, `Limit`.

## Middleware

```go
type Middleware func(Doer) Doer
type Doer interface{ Do(*http.Request) (*http.Response, error) }
type DoerFunc func(*http.Request) (*http.Response, error)
```

`DoerFunc` lets a plain function be a `Doer`. A middleware wraps the next `Doer`. Write your own the same way as the built-in ones.

Order: the first middleware runs closest to the caller. Per-call middleware (the `mws` arguments of `Do`, `Get`, `GetJSON` and so on) run before all client middleware. Within each list, the first runs first.

| Middleware | Effect |
| --- | --- |
| `Header(key, value)` | set a static header. |
| `HeaderFunc(key, fn)` | set `key` to `fn(ctx)`. An empty result skips the header. For per-request values such as a request ID. |
| `UserAgent(ua)` | shorthand for `Header("User-Agent", ua)`. |
| `BearerAuth(fn)` | set `Authorization: Bearer <fn()>`. `fn` runs per request, so a rotating token works. An empty token skips the header. |
| `BasicAuth(user, pass)` | set HTTP Basic credentials. |
| `JSONContent()` | set `Content-Type: application/json` on requests that have a body and no content type. |
| `Timeout(d)` | end a request after `d`. The deadline holds until the caller closes the body. An earlier deadline on the context still applies. |
| `Log(fn)` | call `fn(Event)` once per request after the headers arrive or the request fails. |
| `Retry(opts...)` | see below. |

Every header middleware sets a header only when the request does not have it yet. So the value closest to the caller wins: the request's own header, then per-call middleware, then client middleware. They copy the request first, so the caller's request is never changed.

`Timeout` applies to the whole `next` call. Put it inside `Retry` (after it in the list) for a deadline per attempt, or before `Retry` for one deadline over all attempts. With a custom `*http.Client`, its own `Timeout` already applies per attempt.

`Log` gets an `Event`:

```go
type Event struct {
	Method   string
	URL      string        // redacted with RedactURL
	Status   int           // 0 on a transport error
	Err      error         // a *url.Error has its URL redacted
	Duration time.Duration // until the response headers arrived
}
```

```go
httpclient.Log(func(e httpclient.Event) {
	slog.Info("http", "method", e.Method, "url", e.URL, "status", e.Status, "dur", e.Duration, "err", e.Err)
})
```

`RedactURL(u)` returns `u` as a string with the userinfo replaced by `xxxxx` and the values of these query keys masked (case-insensitive): `token`, `access_token`, `refresh_token`, `id_token`, `api_key`, `apikey`, `key`, `password`, `secret`, `client_secret`, `signature`, `sig`. It works on the raw query, so a pair that `url.ParseQuery` rejects is still masked. It does not change `u`. `StatusError.URL`, `Event.URL` and transport errors use it.

`AsTransport(next, mws...)` returns an `http.RoundTripper` that runs the middleware around `next`. A nil `next` means `http.DefaultTransport`. Use it to put middleware on a plain `*http.Client`, or under other transport wrappers such as otelhttp. Middleware on a `Client` run once per call, but as a transport they run once per redirect hop.

```go
hc := &http.Client{Transport: httpclient.AsTransport(nil, httpclient.Log(logFn))}
c := httpclient.New(base, httpclient.WithHTTPClient(hc))
```

## Retry and RetryAfter

`Retry(opts...)` is a middleware. Defaults:

- 3 attempts in total, including the first.
- Only idempotent requests: GET, HEAD, OPTIONS, TRACE, PUT, DELETE, and any request with an `Idempotency-Key` header.
- A request with a body is retried only if it has `GetBody`. `NewRequest`, the verb methods and `SendJSON` set it for in-memory bodies.
- Retries every transport error (a per-attempt timeout included) and the statuses 429, 500, 502, 503 and 504.
- Backoff is `retry.Jitter(retry.Exponential(250ms, 10s))`, from the `retry` package in this module.
- On 429 and 503 with a `Retry-After` header, the next attempt waits for that time instead of the backoff.
- It never retries once the request context is done. The context error comes back if the context ends during a wait.
- It drains and closes each response it discards. When the attempts run out, it returns the last response or error as is, so a final 503 still reaches your status check.

| Option | Effect |
| --- | --- |
| `RetryAttempts(n)` | total attempts. Zero or less means no limit, so pair that with a context deadline. |
| `RetryBackoff(b)` | a `retry.Backoff`. Nil keeps the default. |
| `RetryIf(fn)` | replace the retry check. `resp` is nil when `err` is not. Context end still stops it. Nil keeps the default. |
| `RetryNonIdempotent()` | also retry POST, PATCH and the rest. Use only when the server handles duplicates. |
| `RetryMaxWait(d)` | longest `Retry-After` to honor. Default 10s. A longer one stops the retries and returns that response. |
| `RetryOnRetry(fn)` | `fn(attempt, resp, err, wait)` runs after a failed attempt that will be repeated, before the wait. `attempt` starts at 1. Do not read or close `resp`. |

`RetryAfter(resp)` parses a `Retry-After` header, as seconds or an HTTP date. It returns the wait and `true`, or `0, false` when the header is missing, negative or does not parse. A date in the past gives `0, true`. You only need it for your own retry logic.

## SafeTransport

```go
hc := &http.Client{Transport: httpclient.SafeTransport(), Timeout: 15 * time.Second}
c := httpclient.New(base, httpclient.WithHTTPClient(hc))
```

Use it when the URL comes from a user, to prevent server-side request forgery. It returns an `*http.Transport` cloned from `http.DefaultTransport` with two changes:

- `Proxy` is nil. A proxy would make the dial go to the proxy, and the check would not see the target.
- The dialer checks every IP it connects to, in `net.Dialer.Control`, after DNS resolution. So redirects and DNS rebinding are covered.

The check blocks private, loopback, link-local, multicast, carrier-grade NAT, documentation, NAT64, 6to4, and other special-purpose ranges. For IPv6 it allows only global unicast `2000::/3`, minus the special-purpose ranges inside it. It blocks any address with an IPv6 zone, and unmaps IPv4-mapped IPv6 addresses before it checks. By default only ports 80 and 443 are allowed.

A blocked dial fails with `*AddressError`, which carries the `Addr` (`netip.AddrPort`). `errors.Is(err, httpclient.ErrDisallowedAddress)` matches it. The error comes back through `http.Client` inside a `*url.Error`, so use `errors.As` or `errors.Is`.

| Option | Effect |
| --- | --- |
| `AllowPorts(ports...)` | ports that may be dialed, instead of 80 and 443. Takes `uint16`. |
| `AllowPrefixes(prefixes...)` | `netip.Prefix` ranges that skip the address blocklist, for example loopback in a test or one internal service. |

`AllowPrefixes` skips only the address check. The port must still be in the allowed ports, so a loopback test server on a random port needs both options:

```go
hc := &http.Client{Transport: httpclient.SafeTransport(
	httpclient.AllowPorts(port),
	httpclient.AllowPrefixes(netip.MustParsePrefix("127.0.0.0/8")),
)}
```

## Testing

[`httpclienttest`](./httpclienttest/README.md) starts an `httptest.Server`, returns a `Client` for it, and records requests. Use it instead of mocking `Doer`.

## Gotchas

- Generic methods: write `c.GetJSON[T](...)`, not `httpclient.GetJSON[T](c, ...)`. There is no package-level `GetJSON`.
- `Get`, `Post` and the other verb methods do not check the status and do not close the body. Close it, or hand it to `DecodeJSON`.
- `DecodeJSON` ignores the client's `WithMaxBodySize` and `WithErrorFunc`.
- `WithErrorFunc` runs only in `GetJSON` and `SendJSON`. Return an error that wraps `se` with `%w`, or `IsStatus` stops matching.
- A `BodyTooLargeError` arrives wrapped in a `decode response` error. Match it with `errors.As`.
- `SendJSON` sets no `Accept`. A `nil` body sends none.
- A 2xx response with an empty body and `Out` other than `NoContent` is a decode error, except for 204. Use `NoContent` for calls with no body to read.
- `Retry` skips POST and PATCH unless you add an `Idempotency-Key` header or `RetryNonIdempotent()`. A body that is not in memory (a pipe, a file) has no `GetBody` and is never retried.
- With `RetryAttempts(0)` a request retries until it works or the context ends.
- `Timeout` before `Retry` in the list is one deadline for all attempts. After it, each attempt has its own.
- The default client has a 30 second timeout. With `WithHTTPClient`, set your own, or a stuck server hangs the call until the context ends.
- A client built with `WithHTTPClient(SafeTransport())` blocks loopback, so tests against `httptest.NewServer` need `AllowPorts` and `AllowPrefixes`.
- `SafeTransport` checks the IP at each dial. It does not filter by hostname.
- Absolute URLs in a path skip the base URL, and with it any base-URL query parameters.

## API

```go
type Doer interface{ Do(req *http.Request) (*http.Response, error) }
type DoerFunc func(*http.Request) (*http.Response, error)
func (f DoerFunc) Do(req *http.Request) (*http.Response, error)
type Middleware func(Doer) Doer

const DefaultTimeout = 30 * time.Second
const DefaultMaxBodySize = 10 << 20

type Client struct{ /* unexported */ }
type Option func(*Client)
func New(baseURL string, opts ...Option) *Client
func WithHTTPClient(hc *http.Client) Option
func WithMiddleware(mws ...Middleware) Option
func WithErrorFunc(fn func(se *StatusError) error) Option
func WithMaxBodySize(n int64) Option

func (c *Client) Do(req *http.Request, mws ...Middleware) (*http.Response, error)
func (c *Client) Get(ctx context.Context, path string, mws ...Middleware) (*http.Response, error)
func (c *Client) Post(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error)
func (c *Client) Put(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error)
func (c *Client) Patch(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error)
func (c *Client) Delete(ctx context.Context, path string, mws ...Middleware) (*http.Response, error)
func (c *Client) NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error)
func (c *Client) GetJSON[Out any](ctx context.Context, path string, mws ...Middleware) (Out, error)
func (c *Client) SendJSON[Out any](ctx context.Context, method, path string, in any, mws ...Middleware) (Out, error)

func Pathf(format string, args ...any) string
func JSONBody(v any) *bytes.Reader
func DecodeJSON[T any](r *http.Response) (T, error)
type NoContent struct{}

type StatusError struct {
	Method     string
	URL        string
	StatusCode int
	Status     string
	Header     http.Header
	Body       []byte
}
func (e *StatusError) Error() string
func (e *StatusError) Message() string
func (e *StatusError) DecodeBody(v any) error
func IsStatus(err error, codes ...int) bool
func CheckStatus(resp *http.Response) error
type BodyTooLargeError struct{ Limit int64 }
func (e *BodyTooLargeError) Error() string
func RedactURL(u *url.URL) string

func BearerAuth(token func() string) Middleware
func BasicAuth(username, password string) Middleware
func JSONContent() Middleware
func Header(key, value string) Middleware
func HeaderFunc(key string, value func(ctx context.Context) string) Middleware
func UserAgent(ua string) Middleware
func Timeout(d time.Duration) Middleware
func Log(fn func(Event)) Middleware
type Event struct {
	Method   string
	URL      string
	Status   int
	Err      error
	Duration time.Duration
}
func AsTransport(next http.RoundTripper, mws ...Middleware) http.RoundTripper

type RetryOption func(*retryConfig)
func Retry(opts ...RetryOption) Middleware
func RetryAttempts(n int) RetryOption
func RetryBackoff(b retry.Backoff) RetryOption
func RetryIf(fn func(resp *http.Response, err error) bool) RetryOption
func RetryNonIdempotent() RetryOption
func RetryOnRetry(fn func(attempt int, resp *http.Response, err error, wait time.Duration)) RetryOption
func RetryMaxWait(d time.Duration) RetryOption
func RetryAfter(resp *http.Response) (time.Duration, bool)

var ErrDisallowedAddress error
type AddressError struct{ Addr netip.AddrPort }
func (e *AddressError) Error() string
func (e *AddressError) Is(target error) bool
type SafeOption func(*safeConfig)
func AllowPorts(ports ...uint16) SafeOption
func AllowPrefixes(prefixes ...netip.Prefix) SafeOption
func SafeTransport(opts ...SafeOption) *http.Transport
```
