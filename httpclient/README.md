# httpclient

```go
import "github.com/hay-kot/appkit/httpclient"
```

httpclient is a thin layer over `net/http.Client`. It joins request paths onto a base URL, runs a middleware chain on every request, and decodes JSON responses. It does not hide `net/http`: methods return a plain `*http.Response`, and you close its body unless `DecodeJSON` does it for you. Stdlib only.

Runnable versions of the snippets here are in [`example_test.go`](./example_test.go).

## Quick start

```go
client := httpclient.New(http.DefaultClient, "https://api.example.com/v1",
	httpclient.BearerAuth(func() string { return os.Getenv("API_TOKEN") }),
	httpclient.JSONContent(),
)

resp, err := client.Post(ctx, "/items", httpclient.JSONBody(item))
if err != nil {
	return err
}
created, err := httpclient.DecodeJSON[Item](resp) // closes resp.Body
var se *httpclient.StatusError
if errors.As(err, &se) && se.StatusCode == http.StatusConflict {
	// se.Body holds the API's error payload
}
```

`New(nil, ...)` uses `http.DefaultClient`. Set timeouts and transport on the `*http.Client` you pass in; httpclient adds none.

## Requests

`Get`, `Post`, `Put`, `Patch` and `Delete` take a context, a path, a body where the verb has one, and optional per-call middleware. They build the request with `http.NewRequestWithContext` and send it through the chain.

| Path | Request URL (base `https://api.example.com/v1`) |
| --- | --- |
| `/items` or `items` | `https://api.example.com/v1/items`: the path always joins onto the base path |
| `""` | `https://api.example.com/v1` |
| `https://other.host/x` | `https://other.host/x`: an absolute `http://` or `https://` URL skips the base (scheme match ignores case) |

Query parameters on the base URL, such as `?api-version=2`, go on every relative request. When the path sets the same parameter, the path's value wins. Absolute URLs do not get the base query.

`Do(req, mws...)` sends a request you built yourself through the same chain. It does not join the base URL or add the base query, so give `req` a full URL.

## Middleware

A `Middleware` is a `func(Doer) Doer`. A `Doer` is anything with `Do(*http.Request) (*http.Response, error)`, such as `*http.Client`. `DoerFunc` turns a plain function into a `Doer`, which is how you write your own middleware:

```go
logStatus := func(next httpclient.Doer) httpclient.Doer {
	return httpclient.DoerFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := next.Do(req)
		if err == nil {
			slog.Info("http", "method", req.Method, "url", req.URL, "status", resp.StatusCode)
		}
		return resp, err
	})
}
```

Built-in middleware:

| Middleware | Effect |
| --- | --- |
| `BearerAuth(token)` | Sets `Authorization: Bearer <token>`. Calls `token` on each request, so it can return a rotated value. An empty token sends no header. |
| `JSONContent()` | Sets `Content-Type: application/json` on requests that have a body. |
| `Header(key, value)` | Sets a static header. |

### Order and precedence

The first middleware in a list is the outermost wrapper and runs first. Per-call middleware runs before the client's middleware. The client's `*http.Client` sends the request last.

The three built-ins set a header only when the request does not have it yet. So the value closest to the caller wins: a header set on the request itself, then per-call middleware, then client middleware. `BearerAuth` does not call `token` when the request already has an `Authorization` header.

The built-ins clone the request before they set a header, so your `*http.Request` is not changed and you can reuse it across goroutines. Write your own middleware the same way: call `req.Clone(req.Context())` before you change headers.

## Responses

`DecodeJSON[T](resp)` decodes the body into a new `T` and closes the body. Before the close it reads up to 4 KiB of what is left, so the transport can reuse the connection.

| Response | Result |
| --- | --- |
| 2xx with a JSON body | the decoded `T`, nil |
| 2xx with an empty body, such as 204 | zero `T`, `io.EOF` |
| 2xx with bad JSON | zero or part-filled `T`, the decode error |
| any other status | zero `T`, `*StatusError` |

`StatusError` has `StatusCode`, `Status` (such as `"404 Not Found"`) and `Body`, which holds up to the first 4 KiB of the response body. Its message is `httpclient: unexpected status 404 Not Found`. The verb methods never return a `StatusError` themselves: a 500 from `Get` is a normal response with a nil error until you call `DecodeJSON` or check `resp.StatusCode`.

`JSONBody(v)` marshals `v` and returns a `*bytes.Reader` for the body argument. It panics when `v` cannot be marshaled, such as a channel or a func, because that is a bug in the caller.

## Gotchas

- When you do not call `DecodeJSON`, close `resp.Body` yourself.
- A leading `/` in a path does not reset to the host root. `New(nil, "https://h/v1").Get(ctx, "/x")` requests `https://h/v1/x`.
- `Do` ignores the base URL. Use the verb methods for relative paths.
- For a 204 or other empty 2xx, check the status and close the body yourself instead of `DecodeJSON`, or treat `io.EOF` as success.
- `JSONContent` does not set the header on `Get` or `Delete`, because they send no body.
- Retries are not built in. Wrap the call in `retry.Do` from [`retry`](../retry/README.md), and mark 4xx `StatusError`s with `retry.Permanent`.

## API

```go
func New(httpClient *http.Client, baseURL string, mws ...Middleware) *Client

type Client struct{ /* unexported */ }
func (c *Client) Do(req *http.Request, mws ...Middleware) (*http.Response, error)
func (c *Client) Get(ctx context.Context, path string, mws ...Middleware) (*http.Response, error)
func (c *Client) Post(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error)
func (c *Client) Put(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error)
func (c *Client) Patch(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error)
func (c *Client) Delete(ctx context.Context, path string, mws ...Middleware) (*http.Response, error)

type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}
type DoerFunc func(*http.Request) (*http.Response, error)
func (f DoerFunc) Do(req *http.Request) (*http.Response, error)

type Middleware func(Doer) Doer
func BearerAuth(token func() string) Middleware
func JSONContent() Middleware
func Header(key, value string) Middleware

func DecodeJSON[T any](r *http.Response) (T, error)
func JSONBody(v any) *bytes.Reader

type StatusError struct {
	StatusCode int
	Status     string // "404 Not Found"
	Body       []byte // first 4 KiB of the response body
}
```
