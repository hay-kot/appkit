package httpclient_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
)

func headerServer(t *testing.T, key string, got *string) string {
	t.Helper()
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		*got = r.Header.Get(key)
	})
	return s.URL
}

func TestHeader_PerCallOverridesClient(t *testing.T) {
	var got string
	c := httpclient.New(headerServer(t, "X-Env", &got), httpclient.WithMiddleware(httpclient.Header("X-Env", "client")))

	resp, err := c.Get(context.Background(), "/", httpclient.Header("X-Env", "call"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got != "call" {
		t.Errorf("X-Env = %q, want per-call value %q", got, "call")
	}
}

func TestHeader_RequestHeaderOverridesClient(t *testing.T) {
	var got string
	url := headerServer(t, "X-Env", &got)
	c := httpclient.New(url, httpclient.WithMiddleware(httpclient.Header("X-Env", "client")))

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Env", "request")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got != "request" {
		t.Errorf("X-Env = %q, want request value %q", got, "request")
	}
}

func TestBearerAuth_PerCallOverridesClient(t *testing.T) {
	var got string
	c := httpclient.New(headerServer(t, "Authorization", &got), httpclient.WithMiddleware(httpclient.BearerAuth(func() string { return "client-token" })))

	resp, err := c.Get(context.Background(), "/",
		httpclient.BearerAuth(func() string { return "call-token" }))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got != "Bearer call-token" {
		t.Errorf("Authorization = %q, want per-call token", got)
	}
}
