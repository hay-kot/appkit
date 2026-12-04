package httpclient_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hay-kot/appkit/httpclient"
	"github.com/hay-kot/appkit/retry"
)

// moreEcho answers with the method, Content-Type and body it received.
func moreEcho() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"method":      r.Method,
			"contentType": r.Header.Get("Content-Type"),
			"accept":      r.Header.Get("Accept"),
			"body":        string(body),
		})
	}))
}

func ExampleClient_SendJSON() {
	srv := moreEcho()
	defer srv.Close()
	c := httpclient.New(srv.URL)
	ctx := context.Background()

	send := func(in any) {
		out, err := c.SendJSON[map[string]string](ctx, http.MethodPost, "/echo", in)
		fmt.Printf("%q %q %q err=%v\n", out["contentType"], out["body"], out["accept"], err)
	}

	send(nil)                                   // no body, no Content-Type
	send(Account{ID: "a1", Name: "Checking"})   // any other value is JSON
	send(url.Values{"q": {"go"}, "n": {"1"}})   // form
	send(strings.NewReader("raw text"))         // io.Reader as is, no Content-Type
	send(map[string]any{"tags": []string{"a"}}) // maps and slices are JSON too
	// Output:
	// "" "" "" err=<nil>
	// "application/json" "{\"id\":\"a1\",\"name\":\"Checking\"}" "" err=<nil>
	// "application/x-www-form-urlencoded" "n=1&q=go" "" err=<nil>
	// "" "raw text" "" err=<nil>
	// "application/json" "{\"tags\":[\"a\"]}" "" err=<nil>
}

func ExampleNoContent() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL)
	_, err := c.SendJSON[httpclient.NoContent](context.Background(), http.MethodDelete, httpclient.Pathf("/accounts/%s", "a1"), nil)
	fmt.Println(err)
	// Output: <nil>
}

func ExampleClient_GetJSON_perCall() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"env":%q}`, r.Header.Get("X-Env"))
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL, httpclient.WithMiddleware(httpclient.Header("X-Env", "client")))
	ctx := context.Background()

	out, _ := c.GetJSON[map[string]string](ctx, "/")
	fmt.Println(out["env"])

	// A per-call middleware runs before the client's, so its header wins.
	out, _ = c.GetJSON[map[string]string](ctx, "/", httpclient.Header("X-Env", "call"))
	fmt.Println(out["env"])
	// Output:
	// client
	// call
}

func ExampleClient_NewRequest() {
	srv := moreEcho()
	defer srv.Close()
	c := httpclient.New(srv.URL+"/api/", httpclient.WithMiddleware(httpclient.JSONContent()))

	req, err := c.NewRequest(context.Background(), http.MethodPost, "/items", strings.NewReader(`{"n":1}`))
	if err != nil {
		fmt.Println(err)
		return
	}
	req.Header.Set("X-Trace", "t1")
	fmt.Println(req.URL.Path, req.GetBody != nil)

	resp, err := c.Do(req) //nolint:bodyclose // DecodeJSON closes it
	if err != nil {
		fmt.Println(err)
		return
	}
	out, err := httpclient.DecodeJSON[map[string]string](resp)
	fmt.Println(out["contentType"], err)
	// Output:
	// /api/items true
	// application/json <nil>
}

func ExampleDecodeJSON() {
	srv := exampleServer()
	defer srv.Close()
	c := httpclient.New(srv.URL)

	resp, err := c.Get(context.Background(), httpclient.Pathf("/api/v1/accounts/%s", "acc 1")) //nolint:bodyclose // DecodeJSON closes it
	if err != nil {
		fmt.Println(err)
		return
	}
	acc, err := httpclient.DecodeJSON[Account](resp)
	fmt.Println(acc.Name, err)

	resp, _ = c.Get(context.Background(), "/api/v1/accounts/missing") //nolint:bodyclose // DecodeJSON closes it
	_, err = httpclient.DecodeJSON[Account](resp)
	fmt.Println(httpclient.IsStatus(err, http.StatusNotFound))
	// Output:
	// Checking <nil>
	// true
}

func ExampleStatusError_DecodeBody() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"message":"name is required","field":"name"}}`))
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL)
	_, err := c.SendJSON[Account](context.Background(), http.MethodPost, "/accounts", Account{})

	var se *httpclient.StatusError
	if !errors.As(err, &se) {
		fmt.Println("not a status error:", err)
		return
	}
	var payload struct {
		Error struct{ Field string }
	}
	_ = se.DecodeBody(&payload)
	fmt.Println(se.StatusCode, se.Message(), payload.Error.Field)
	// Output: 422 name is required name
}

func ExampleStatusError_Message() {
	for _, body := range []string{
		`{"message":"top level"}`,
		`{"error":"flat"}`,
		`{"error":{"message":"nested"}}`,
		`{"detail":"problem detail"}`,
		`{"error_description":"oauth style"}`,
		"plain text\nsecond line",
		`<html>oops</html>`,
		`[1,2]`,
	} {
		se := &httpclient.StatusError{StatusCode: 400, Body: []byte(body)}
		fmt.Printf("%q\n", se.Message())
	}
	// Output:
	// "top level"
	// "flat"
	// "nested"
	// "problem detail"
	// "oauth style"
	// "plain text"
	// ""
	// ""
}

func ExampleWithErrorFunc() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/teapot" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no such thing"}`))
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL, httpclient.WithErrorFunc(func(se *httpclient.StatusError) error {
		if se.StatusCode != http.StatusNotFound {
			return nil // keep the *StatusError
		}
		return fmt.Errorf("lookup failed: %s: %w", se.Message(), se) // %w keeps IsStatus working
	}))
	ctx := context.Background()

	_, err := c.GetJSON[Account](ctx, "/thing")
	fmt.Println(strings.Replace(err.Error(), srv.URL, "", 1), httpclient.IsStatus(err, http.StatusNotFound))

	_, err = c.GetJSON[Account](ctx, "/teapot")
	var se *httpclient.StatusError
	fmt.Println(errors.As(err, &se), se.StatusCode)
	// Output:
	// lookup failed: no such thing: httpclient: GET /thing: 404 Not Found: no such thing true
	// true 418
}

func ExampleWithMaxBodySize() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"a1","name":"a name that is too long for the limit"}`))
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL, httpclient.WithMaxBodySize(16))
	_, err := c.GetJSON[Account](context.Background(), "/")
	var tooLarge *httpclient.BodyTooLargeError
	fmt.Println(errors.As(err, &tooLarge), tooLarge.Limit)
	fmt.Println(err)

	unlimited := httpclient.New(srv.URL, httpclient.WithMaxBodySize(0))
	acc, err := unlimited.GetJSON[Account](context.Background(), "/")
	fmt.Println(acc.ID, err)
	// Output:
	// true 16
	// httpclient: decode response: httpclient: response body exceeds 16 bytes
	// a1 <nil>
}

func ExampleCheckStatus() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			_, _ = w.Write([]byte("fine"))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("try later"))
	}))
	defer srv.Close()
	c := httpclient.New(srv.URL)
	ctx := context.Background()

	resp, _ := c.Get(ctx, "/ok")
	err := httpclient.CheckStatus(resp) // nil: the body is still open for the caller
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	fmt.Println(err, string(body))

	resp, _ = c.Get(ctx, "/down")      //nolint:bodyclose // CheckStatus closes it
	err = httpclient.CheckStatus(resp) // closes the body
	fmt.Println(httpclient.IsStatus(err, 502, 503), httpclient.IsStatus(err, 404), httpclient.IsStatus(err))
	// Output:
	// <nil> fine
	// true false true
}

func ExampleRetry() {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"id":"a1","name":"ok"}`))
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL, httpclient.WithMiddleware(httpclient.Retry(
		httpclient.RetryBackoff(retry.Constant(time.Millisecond)),
		httpclient.RetryOnRetry(func(attempt int, resp *http.Response, err error, wait time.Duration) {
			fmt.Println("retry after attempt", attempt, "status", resp.StatusCode)
		}),
	)))
	ctx := context.Background()

	acc, err := c.GetJSON[Account](ctx, "/")
	fmt.Println(acc.Name, err, "calls:", hits.Load())

	// A POST is not idempotent, so it is sent once and the 503 comes back.
	hits.Store(0)
	_, err = c.SendJSON[Account](ctx, http.MethodPost, "/", Account{})
	fmt.Println(httpclient.IsStatus(err, 503), "calls:", hits.Load())

	// An Idempotency-Key header makes the same POST safe to repeat.
	hits.Store(0)
	req, _ := c.NewRequest(ctx, http.MethodPost, "/", strings.NewReader("{}"))
	req.Header.Set("Idempotency-Key", "k1")
	resp, err := c.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		fmt.Println(resp.StatusCode, "calls:", hits.Load())
	}
	// Output:
	// retry after attempt 1 status 503
	// retry after attempt 2 status 503
	// ok <nil> calls: 3
	// true calls: 1
	// retry after attempt 1 status 503
	// retry after attempt 2 status 503
	// 200 calls: 3
}

func ExampleRetryMaxWait() {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL, httpclient.WithMiddleware(httpclient.Retry(
		httpclient.RetryMaxWait(time.Second),
		httpclient.RetryBackoff(retry.Constant(time.Millisecond)),
	)))
	_, err := c.GetJSON[Account](context.Background(), "/")
	fmt.Println(httpclient.IsStatus(err, http.StatusTooManyRequests), "calls:", hits.Load())
	// Output: true calls: 1
}

func ExampleRetryAfter() {
	withHeader := func(v string) *http.Response {
		return &http.Response{Header: http.Header{"Retry-After": {v}}}
	}
	for _, v := range []string{"3", "0", "-1", "soon", ""} {
		d, ok := httpclient.RetryAfter(withHeader(v)) //nolint:bodyclose // synthetic response
		fmt.Printf("%q: %v %v\n", v, d, ok)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	d, ok := httpclient.RetryAfter(withHeader(past)) //nolint:bodyclose // synthetic response
	fmt.Println("past date:", d, ok)
	// Output:
	// "3": 3s true
	// "0": 0s true
	// "-1": 0s false
	// "soon": 0s false
	// "": 0s false
	// past date: 0s true
}

func ExampleTimeout() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()

	// Timeout sits inside Retry, so each attempt gets its own 20ms.
	var attempts atomic.Int32
	c := httpclient.New(srv.URL, httpclient.WithMiddleware(
		httpclient.Retry(
			httpclient.RetryAttempts(2),
			httpclient.RetryBackoff(retry.Constant(time.Millisecond)),
			httpclient.RetryOnRetry(func(int, *http.Response, error, time.Duration) { attempts.Add(1) }),
		),
		httpclient.Timeout(20*time.Millisecond),
	))
	_, err := c.GetJSON[Account](context.Background(), "/")
	fmt.Println(errors.Is(err, context.DeadlineExceeded), "retries:", attempts.Load())
	// Output: true retries: 1
}

func ExampleLog() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL, httpclient.WithMiddleware(httpclient.Log(func(e httpclient.Event) {
		fmt.Println(e.Method, strings.TrimPrefix(e.URL, srv.URL), e.Status, e.Err)
	})))
	resp, err := c.Get(context.Background(), "/export?token=s3cret&page=2")
	if err == nil {
		_ = resp.Body.Close()
	}
	// Output: GET /export?token=xxxxx&page=2 202 <nil>
}

func ExampleHeaderFunc() {
	type ctxKey struct{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":%q}`, r.Header.Get("X-Request-ID"))
	}))
	defer srv.Close()

	c := httpclient.New(srv.URL, httpclient.WithMiddleware(
		httpclient.HeaderFunc("X-Request-ID", func(ctx context.Context) string {
			id, _ := ctx.Value(ctxKey{}).(string)
			return id // empty skips the header
		}),
	))
	ctx := context.WithValue(context.Background(), ctxKey{}, "req-7")
	acc, _ := c.GetJSON[Account](ctx, "/")
	fmt.Printf("%q\n", acc.ID)

	acc, _ = c.GetJSON[Account](context.Background(), "/")
	fmt.Printf("%q\n", acc.ID)
	// Output:
	// "req-7"
	// ""
}

func ExampleAsTransport() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.UserAgent()))
	}))
	defer srv.Close()

	hc := &http.Client{Transport: httpclient.AsTransport(nil, httpclient.UserAgent("plain-client/1"))}
	resp, err := hc.Get(srv.URL)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	fmt.Println(string(body))
	// Output: plain-client/1
}

func ExampleRedactURL() {
	u, _ := url.Parse("https://alice:hunter2@example.com/p?token=abc&page=2&API_KEY=z")
	fmt.Println(httpclient.RedactURL(u))
	fmt.Println(u.User.Username()) // the input is not changed
	// Output:
	// https://xxxxx@example.com/p?token=xxxxx&page=2&API_KEY=xxxxx
	// alice
}

func moreLoopbackPort(srv *httptest.Server) uint16 {
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	n, _ := strconv.ParseUint(p, 10, 16)
	return uint16(n)
}

func ExampleSafeTransport() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	// The test server listens on loopback, which SafeTransport blocks.
	port := moreLoopbackPort(srv)
	hc := &http.Client{Transport: httpclient.SafeTransport(httpclient.AllowPorts(port))}
	c := httpclient.New(srv.URL, httpclient.WithHTTPClient(hc))

	_, err := c.Get(context.Background(), "/") //nolint:bodyclose // error path
	var ae *httpclient.AddressError
	fmt.Println(errors.As(err, &ae), errors.Is(err, httpclient.ErrDisallowedAddress))
	fmt.Println(ae.Addr.Addr())
	// Output:
	// true true
	// 127.0.0.1
}

func ExampleAllowPrefixes() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"a1"}`))
	}))
	defer srv.Close()
	port := moreLoopbackPort(srv)
	loopback := netip.MustParsePrefix("127.0.0.0/8")

	// The prefix alone is not enough: the port must be allowed too.
	onlyPrefix := &http.Client{Transport: httpclient.SafeTransport(httpclient.AllowPrefixes(loopback))}
	_, err := httpclient.New(srv.URL, httpclient.WithHTTPClient(onlyPrefix)).Get(context.Background(), "/") //nolint:bodyclose // error path
	fmt.Println(errors.Is(err, httpclient.ErrDisallowedAddress))

	both := &http.Client{Transport: httpclient.SafeTransport(httpclient.AllowPorts(port), httpclient.AllowPrefixes(loopback))}
	acc, err := httpclient.New(srv.URL, httpclient.WithHTTPClient(both)).GetJSON[Account](context.Background(), "/")
	fmt.Println(acc.ID, err)
	// Output:
	// true
	// a1 <nil>
}

func ExampleAllowPorts() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	port := moreLoopbackPort(srv)

	// A port that is not listed is refused before the address check matters.
	other := port + 1
	if other == 0 {
		other = 8080
	}
	hc := &http.Client{Transport: httpclient.SafeTransport(
		httpclient.AllowPorts(other),
		httpclient.AllowPrefixes(netip.MustParsePrefix("127.0.0.0/8")),
	)}
	_, err := httpclient.New(srv.URL, httpclient.WithHTTPClient(hc)).Get(context.Background(), "/") //nolint:bodyclose // error path
	fmt.Println(errors.Is(err, httpclient.ErrDisallowedAddress))
	// Output: true
}
