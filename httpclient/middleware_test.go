package httpclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hay-kot/appkit/httpclient"
)

type ctxKey struct{}

func TestHeaderFunc(t *testing.T) {
	var got []string
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("X-Request-ID"))
	})
	c := httpclient.New(s.URL, httpclient.WithMiddleware(httpclient.HeaderFunc("X-Request-ID", func(ctx context.Context) string {
		v, _ := ctx.Value(ctxKey{}).(string)
		return v
	})))

	for _, ctx := range []context.Context{
		context.WithValue(context.Background(), ctxKey{}, "req-1"),
		context.Background(),
	} {
		resp, err := c.Get(ctx, "/")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	resp, err := c.Get(context.WithValue(context.Background(), ctxKey{}, "ignored"), "/", httpclient.Header("X-Request-ID", "call"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if strings.Join(got, ",") != "req-1,,call" {
		t.Errorf("got %q", got)
	}
}

func TestBasicAuth(t *testing.T) {
	var user, pass string
	var ok bool
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok = r.BasicAuth()
	})
	c := httpclient.New(s.URL, httpclient.WithMiddleware(httpclient.BasicAuth("u", "p")))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if !ok || user != "u" || pass != "p" {
		t.Errorf("got %q %q %v", user, pass, ok)
	}

	var auth string
	s2 := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) { auth = r.Header.Get("Authorization") })
	c2 := httpclient.New(s2.URL, httpclient.WithMiddleware(httpclient.BasicAuth("u", "p")))
	resp, err = c2.Get(context.Background(), "/", httpclient.BearerAuth(func() string { return "t" }))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if auth != "Bearer t" {
		t.Errorf("Authorization = %q, want per-call bearer kept", auth)
	}
}

func TestUserAgent(t *testing.T) {
	var got string
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) { got = r.UserAgent() })
	resp, err := httpclient.New(s.URL, httpclient.WithMiddleware(httpclient.UserAgent("tally/1"))).Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got != "tally/1" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("body"))
	})
	c := httpclient.New(s.URL)

	_, err := c.Get(context.Background(), "/slow", httpclient.Timeout(20*time.Millisecond)) //nolint:bodyclose // err path
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("want DeadlineExceeded, got %v", err)
	}

	resp, err := c.Get(context.Background(), "/fast", httpclient.Timeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil || string(b) != "body" {
		t.Errorf("body read after headers: %q, %v", b, err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Error(err)
	}
}

func TestLog(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	var mu sync.Mutex
	var events []httpclient.Event
	logFn := func(e httpclient.Event) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, e)
	}

	resp, err := httpclient.New(s.URL, httpclient.WithMiddleware(httpclient.Log(logFn))).Get(context.Background(), "/a?token=sekrit")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	_, _ = httpclient.New("http://127.0.0.1:1", httpclient.WithMiddleware(httpclient.Log(logFn))).Get(context.Background(), "/") //nolint:bodyclose // err path

	if len(events) != 2 {
		t.Fatalf("got %d events", len(events))
	}
	ok := events[0]
	if ok.Method != http.MethodGet || ok.Status != http.StatusTeapot || ok.Err != nil || ok.Duration <= 0 {
		t.Errorf("event = %+v", ok)
	}
	if strings.Contains(ok.URL, "sekrit") || !strings.Contains(ok.URL, "/a?token=xxxxx") {
		t.Errorf("URL = %q, want redacted", ok.URL)
	}
	if fail := events[1]; fail.Err == nil || fail.Status != 0 {
		t.Errorf("failed event = %+v", fail)
	}
}

func TestAsTransport_RunsPerRedirectHop(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(r.Header.Get("X-Hop")))
	})
	var paths []string
	logFn := func(e httpclient.Event) { paths = append(paths, e.URL) }
	hc := &http.Client{Transport: httpclient.AsTransport(nil, httpclient.Log(logFn), httpclient.Header("X-Hop", "set"))}

	resp, err := httpclient.New(s.URL, httpclient.WithHTTPClient(hc)).Get(context.Background(), "/old")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if len(paths) != 2 || !strings.HasSuffix(paths[0], "/old") || !strings.HasSuffix(paths[1], "/new") {
		t.Errorf("hops = %v", paths)
	}
	if string(b) != "set" {
		t.Errorf("X-Hop on final hop = %q", b)
	}
}
