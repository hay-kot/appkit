package httpclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hay-kot/appkit/httpclient"
	"github.com/hay-kot/appkit/retry"
)

// flaky answers with statuses in order, then 200 for every later request.
func flaky(t *testing.T, calls *atomic.Int32, bodies *[]string, statuses ...int) string {
	t.Helper()
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1))
		if bodies != nil {
			b, _ := io.ReadAll(r.Body)
			*bodies = append(*bodies, string(b))
		}
		if n <= len(statuses) {
			w.WriteHeader(statuses[n-1])
			_, _ = w.Write([]byte("fail"))
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	return s.URL
}

func noWait() httpclient.RetryOption { return httpclient.RetryBackoff(retry.Constant(0)) }

func TestRetry_RetriesThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	c := httpclient.New(flaky(t, &calls, nil, 503, 502), httpclient.WithMiddleware(httpclient.Retry(noWait())))

	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(b) != "ok" || calls.Load() != 3 {
		t.Errorf("body %q after %d calls", b, calls.Load())
	}
}

func TestRetry_ReturnsLastResponseWhenAttemptsRunOut(t *testing.T) {
	var calls atomic.Int32
	c := httpclient.New(flaky(t, &calls, nil, 500, 500, 500, 500), httpclient.WithMiddleware(httpclient.Retry(noWait(), httpclient.RetryAttempts(2))))

	_, err := c.GetJSON[user](context.Background(), "/")
	if !httpclient.IsStatus(err, 500) {
		t.Errorf("want 500 StatusError, got %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}
}

func TestRetry_DoesNotRetryOtherStatuses(t *testing.T) {
	var calls atomic.Int32
	c := httpclient.New(flaky(t, &calls, nil, 400), httpclient.WithMiddleware(httpclient.Retry(noWait())))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 400 || calls.Load() != 1 {
		t.Errorf("status %d after %d calls", resp.StatusCode, calls.Load())
	}
}

func TestRetry_Idempotency(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name  string
		opts  []httpclient.RetryOption
		mws   []httpclient.Middleware
		calls int32
	}{
		{"post not retried", nil, nil, 1},
		{"post with Idempotency-Key", nil, []httpclient.Middleware{httpclient.Header("Idempotency-Key", "k")}, 2},
		{"post with RetryNonIdempotent", []httpclient.RetryOption{httpclient.RetryNonIdempotent()}, nil, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			var bodies []string
			c := httpclient.New(flaky(t, &calls, &bodies, 503), httpclient.WithMiddleware(httpclient.Retry(append(tt.opts, noWait())...)))
			resp, err := c.Post(ctx, "/", strings.NewReader("payload"), tt.mws...)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if calls.Load() != tt.calls {
				t.Errorf("calls = %d, want %d", calls.Load(), tt.calls)
			}
			for i, b := range bodies {
				if b != "payload" {
					t.Errorf("attempt %d body = %q, want it replayed", i+1, b)
				}
			}
		})
	}
}

type onlyReader struct{ io.Reader }

func TestRetry_BodyWithoutGetBodyIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	c := httpclient.New(flaky(t, &calls, nil, 503), httpclient.WithMiddleware(httpclient.Retry(noWait())))
	resp, err := c.Put(context.Background(), "/", onlyReader{strings.NewReader("x")})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestRetry_TransportErrors(t *testing.T) {
	var calls atomic.Int32
	failing := func(httpclient.Doer) httpclient.Doer {
		return httpclient.DoerFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, errors.New("connection reset")
		})
	}
	c := httpclient.New("http://example.invalid", httpclient.WithMiddleware(httpclient.Retry(noWait()), failing))
	_, err := c.Get(context.Background(), "/") //nolint:bodyclose // err path
	if err == nil || err.Error() != "connection reset" || calls.Load() != 3 {
		t.Errorf("err %v after %d calls", err, calls.Load())
	}

	calls.Store(0)
	ctx, cancel := context.WithCancel(context.Background())
	canceled := func(httpclient.Doer) httpclient.Doer {
		return httpclient.DoerFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			cancel()
			return nil, context.Canceled
		})
	}
	c = httpclient.New("http://example.invalid", httpclient.WithMiddleware(httpclient.Retry(noWait()), canceled))
	_, _ = c.Get(ctx, "/") //nolint:bodyclose // err path
	if calls.Load() != 1 {
		t.Errorf("retried after the request context ended: %d calls", calls.Load())
	}
}

func TestRetry_RetriesPerAttemptTimeout(t *testing.T) {
	var calls atomic.Int32
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	c := httpclient.New(s.URL, httpclient.WithMiddleware(
		httpclient.Retry(noWait()),
		httpclient.Timeout(100*time.Millisecond),
	))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatalf("want the second attempt to succeed, got %v", err)
	}
	_ = resp.Body.Close()
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}
}

func TestRetryOnRetry(t *testing.T) {
	var calls atomic.Int32
	type seen struct {
		attempt int
		status  int
	}
	var got []seen
	hook := httpclient.RetryOnRetry(func(attempt int, resp *http.Response, err error, _ time.Duration) {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		got = append(got, seen{attempt, status})
	})
	c := httpclient.New(flaky(t, &calls, nil, 503, 502), httpclient.WithMiddleware(httpclient.Retry(noWait(), hook)))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if len(got) != 2 || got[0] != (seen{1, 503}) || got[1] != (seen{2, 502}) {
		t.Errorf("hook calls = %+v", got)
	}
}

func TestRetry_RetryIf(t *testing.T) {
	var calls atomic.Int32
	only404 := httpclient.RetryIf(func(resp *http.Response, err error) bool { return err == nil && resp.StatusCode == 404 })
	c := httpclient.New(flaky(t, &calls, nil, 404, 503), httpclient.WithMiddleware(httpclient.Retry(noWait(), only404)))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 503 || calls.Load() != 2 {
		t.Errorf("status %d after %d calls", resp.StatusCode, calls.Load())
	}
}

func TestRetry_RetryAfter(t *testing.T) {
	var calls atomic.Int32
	var gap atomic.Int64
	var last atomic.Int64
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UnixNano()
		if prev := last.Swap(now); prev != 0 {
			gap.Store(now - prev)
		}
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte("ok"))
		}
	})
	c := httpclient.New(s.URL, httpclient.WithMiddleware(httpclient.Retry(noWait())))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if calls.Load() != 2 || time.Duration(gap.Load()) < 900*time.Millisecond {
		t.Errorf("calls %d, gap %v, want 2 calls about 1s apart", calls.Load(), time.Duration(gap.Load()))
	}
}

func TestRetry_RetryAfterOverMaxWaitStops(t *testing.T) {
	var calls atomic.Int32
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	c := httpclient.New(s.URL, httpclient.WithMiddleware(httpclient.Retry(noWait())))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 503 || calls.Load() != 1 {
		t.Errorf("status %d after %d calls", resp.StatusCode, calls.Load())
	}
}

func TestRetry_ContextEndsDuringWait(t *testing.T) {
	var calls atomic.Int32
	c := httpclient.New(flaky(t, &calls, nil, 503, 503, 503),
		httpclient.WithMiddleware(httpclient.Retry(httpclient.RetryBackoff(retry.Constant(time.Minute)))))
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	resp, err := c.Get(ctx, "/") //nolint:bodyclose // err path
	if resp != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, %v; want nil response and DeadlineExceeded", resp, err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d", calls.Load())
	}
}

func TestRetryAfter(t *testing.T) {
	tests := []struct {
		header string
		want   time.Duration
		ok     bool
	}{
		{"", 0, false},
		{"5", 5 * time.Second, true},
		{" 0 ", 0, true},
		{"-1", 0, false},
		{"soon", 0, false},
		{"Wed, 21 Oct 2015 07:28:00 GMT", 0, true},
	}
	for _, tt := range tests {
		resp := &http.Response{Header: http.Header{}}
		if tt.header != "" {
			resp.Header.Set("Retry-After", tt.header)
		}
		got, ok := httpclient.RetryAfter(resp)
		if got != tt.want || ok != tt.ok {
			t.Errorf("RetryAfter(%q) = %v, %v; want %v, %v", tt.header, got, ok, tt.want, tt.ok)
		}
	}

	future := &http.Response{Header: http.Header{"Retry-After": {time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)}}}
	if d, ok := httpclient.RetryAfter(future); !ok || d < 58*time.Minute || d > time.Hour {
		t.Errorf("future date: %v, %v", d, ok)
	}
}
