# httpclienttest

```go
import "github.com/hay-kot/appkit/httpclient/httpclienttest"
```

httpclienttest helps test code that uses [`httpclient`](../README.md). `New` starts a real `httptest.Server` and gives you a `Client` pointed at it, `Respond` and `JSON` build canned handlers, and `Recorder` captures the requests your code sent. Because the server is real, the whole stack runs: middleware, retry, JSON encoding and status handling.

Runnable versions of every snippet here are in [`example_test.go`](./example_test.go).

## Quick start

```go
func TestLoadAccount(t *testing.T) {
	var rec httpclienttest.Recorder
	c := httpclienttest.New(t,
		httpclienttest.JSON(http.StatusOK, Account{ID: "a1", Name: "Checking"}),
		httpclient.WithMiddleware(rec.Middleware()),
	)

	acc, err := c.GetJSON[Account](context.Background(), "/accounts/a1")
	if err != nil {
		t.Fatal(err)
	}
	if acc.Name != "Checking" || rec.Requests()[0].URL.Path != "/accounts/a1" {
		t.Errorf("got %+v", acc)
	}
}
```

## Servers and handlers

`New(t, h, opts...)` starts an `httptest.Server` for the handler `h`, closes it with `t.Cleanup`, and returns a `*httpclient.Client` for the server URL. The client uses the server's own `*http.Client`. Your `opts` apply after that, so a `WithHTTPClient` option replaces it. Pass any `http.Handler`, such as a `http.ServeMux` with several routes, a `http.HandlerFunc`, or one of the helpers below.

- `Respond(status, body)` answers every request with `status` and the string `body`. It sets no Content-Type.
- `JSON(status, v)` answers every request with `status` and `v` encoded as JSON, with `Content-Type: application/json`. It encodes once up front and panics if `v` cannot be encoded.

Both return `http.HandlerFunc`, which is also an `http.Handler`, so they go straight into `New`.

## Recording requests

`Recorder` keeps a copy of each request that passes through its middleware, body included. The zero value is ready to use, and it is safe for concurrent use.

- `Middleware()` returns the `httpclient.Middleware` to register with `WithMiddleware`. It reads the whole body, then sends an identical body on with `GetBody` set, so `httpclient.Retry` can still replay it.
- `Requests()` returns copies in the order sent. Each copy has a fresh body you can read. A request with no body has `http.NoBody`.

Register the recorder where you want to observe requests. A recorder placed inside `Retry` sees every attempt. One placed before `Retry` in the list sees the call once.

## Gotchas

- The server is real and on loopback. A client built with `httpclient.SafeTransport` refuses it unless you pass `AllowPorts` and `AllowPrefixes`.
- The server's `*http.Client` has no timeout, so the 30 second `httpclient.DefaultTimeout` does not apply. Add `httpclient.Timeout` as middleware to test timeouts.
- The handlers answer every path and method the same way. Use your own `http.ServeMux` to vary by route.

## API

```go
func New(t testing.TB, h http.Handler, opts ...httpclient.Option) *httpclient.Client
func Respond(status int, body string) http.HandlerFunc
func JSON(status int, v any) http.HandlerFunc

type Recorder struct{ /* unexported */ }
func (r *Recorder) Middleware() httpclient.Middleware
func (r *Recorder) Requests() []*http.Request
```
