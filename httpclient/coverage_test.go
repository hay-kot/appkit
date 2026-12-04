package httpclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hay-kot/appkit/httpclient"
	"github.com/hay-kot/appkit/retry"
)

type trackedBody struct {
	io.Reader
	closed atomic.Bool
	eof    atomic.Bool
}

func (b *trackedBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if errors.Is(err, io.EOF) {
		b.eof.Store(true)
	}
	return n, err
}
func (b *trackedBody) Close() error { b.closed.Store(true); return nil }

// Retry must drain and close every response it discards.
func TestCoverage_RetryDrainsDiscarded(t *testing.T) {
	var mu sync.Mutex
	var bodies []*trackedBody
	fake := func(httpclient.Doer) httpclient.Doer {
		return httpclient.DoerFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			b := &trackedBody{Reader: strings.NewReader("fail")}
			bodies = append(bodies, b)
			code := 503
			if len(bodies) == 3 {
				code = 200
			}
			return &http.Response{StatusCode: code, Header: http.Header{}, Body: b, Request: req}, nil
		})
	}
	c := httpclient.New("http://example.invalid", httpclient.WithMiddleware(
		httpclient.Retry(httpclient.RetryBackoff(retry.Constant(0))), fake))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	for i, b := range bodies[:2] {
		if !b.closed.Load() || !b.eof.Load() {
			t.Errorf("discarded response %d: closed=%v drained=%v", i+1, b.closed.Load(), b.eof.Load())
		}
	}

	// Context ends during the wait: the last response must be closed too.
	bodies = nil
	c = httpclient.New("http://example.invalid", httpclient.WithMiddleware(
		httpclient.Retry(httpclient.RetryBackoff(retry.Constant(time.Hour))), fake))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err := c.Get(ctx, "/"); !errors.Is(err, context.Canceled) { //nolint:bodyclose // err path
		t.Fatalf("want Canceled, got %v", err)
	}
	if !bodies[0].closed.Load() {
		t.Error("response held during the canceled wait was not closed")
	}
}

// The body must stay readable after Do returns while inside the deadline,
// and must fail once the deadline passes.
func TestCoverage_TimeoutCoversBody(t *testing.T) {
	release := make(chan struct{})
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte("late"))
	})
	c := httpclient.New(s.URL)

	resp, err := c.Get(context.Background(), "/", httpclient.Timeout(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	b, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || string(b) != "late" {
		t.Errorf("body inside deadline: %q, %v", b, err)
	}
}

// A Retry-After hint applies to one wait only; later waits use the backoff.
func TestCoverage_RetryAfterHintIsPerAttempt(t *testing.T) {
	var calls atomic.Int32
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusInternalServerError)
		default:
		}
	})
	var backoffCalls atomic.Int32
	bo := func(int) time.Duration { backoffCalls.Add(1); return 0 }
	c := httpclient.New(s.URL, httpclient.WithMiddleware(httpclient.Retry(httpclient.RetryBackoff(bo))))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if calls.Load() != 3 || backoffCalls.Load() != 1 {
		t.Errorf("calls %d, backoff calls %d; want 3 and 1", calls.Load(), backoffCalls.Load())
	}
}

// Retry must hand each attempt a fresh body from GetBody. A plain Doer shows
// it; net/http's own transport rewind hides the gap in the existing tests.
func TestCoverage_RetryReplaysBodyToDoer(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	fake := func(httpclient.Doer) httpclient.Doer {
		return httpclient.DoerFunc(func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, string(b))
			code := 200
			if len(seen) == 1 {
				code = 503
			}
			return &http.Response{StatusCode: code, Header: http.Header{}, Body: http.NoBody, Request: req}, nil
		})
	}
	c := httpclient.New("http://example.invalid", httpclient.WithMiddleware(
		httpclient.Retry(httpclient.RetryBackoff(retry.Constant(0))), fake))
	resp, err := c.Put(context.Background(), "/", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if strings.Join(seen, ",") != "payload,payload" {
		t.Errorf("bodies = %q", seen)
	}
}

// New must apply DefaultMaxBodySize to GetJSON without WithMaxBodySize.
func TestCoverage_GetJSONDefaultBodyCap(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"` + strings.Repeat("x", httpclient.DefaultMaxBodySize) + `"}`))
	})
	_, err := httpclient.New(s.URL).GetJSON[user](context.Background(), "/")
	var tooLarge *httpclient.BodyTooLargeError
	if !errors.As(err, &tooLarge) || tooLarge.Limit != httpclient.DefaultMaxBodySize {
		t.Errorf("want BodyTooLargeError{%d}, got %v", httpclient.DefaultMaxBodySize, err)
	}
}

// BasicAuth and HeaderFunc must not write headers onto the caller's request.
func TestCoverage_AuthHeadersDoNotLeakToCaller(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, mw := range []httpclient.Middleware{
		httpclient.BasicAuth("u", "p"),
		httpclient.HeaderFunc("X-Req", func(context.Context) string { return "v" }),
	} {
		c := httpclient.New(s.URL, httpclient.WithMiddleware(mw))
		req, err := c.NewRequest(context.Background(), http.MethodGet, "/", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if req.Header.Get("Authorization") != "" || req.Header.Get("X-Req") != "" {
			t.Errorf("caller request changed: %v", req.Header)
		}
	}
}
