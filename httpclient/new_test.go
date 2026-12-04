package httpclient_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hay-kot/appkit/httpclient"
)

func TestNew_WithHTTPClientTimeoutApplies(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	})
	hc := &http.Client{Timeout: 50 * time.Millisecond}
	_, err := httpclient.New(s.URL, httpclient.WithHTTPClient(hc)).Get(context.Background(), "/") //nolint:bodyclose // err path
	if err == nil {
		t.Fatal("want timeout error from WithHTTPClient client")
	}
}

func TestNew_WithHTTPClientIsNotChanged(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {})
	hc := &http.Client{}
	c := httpclient.New(s.URL, httpclient.WithHTTPClient(hc), httpclient.WithMiddleware(httpclient.Header("X-A", "1")))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if hc.Timeout != 0 || hc.Transport != nil {
		t.Errorf("WithHTTPClient client changed: %+v", hc)
	}
}

func TestNew_WithMiddlewareAccumulatesInOrder(t *testing.T) {
	var order []string
	mw := func(name string) httpclient.Middleware {
		return func(next httpclient.Doer) httpclient.Doer {
			return httpclient.DoerFunc(func(r *http.Request) (*http.Response, error) {
				order = append(order, name)
				return next.Do(r)
			})
		}
	}
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {})
	c := httpclient.New(s.URL, httpclient.WithMiddleware(mw("A"), mw("B")), httpclient.WithMiddleware(mw("C")))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if strings.Join(order, "") != "ABC" {
		t.Errorf("order = %v, want A B C", order)
	}
}

func TestClient_NewRequestJoinsBaseAndSetsGetBody(t *testing.T) {
	c := httpclient.New("https://api.example.com/v1/?key=k")
	req, err := c.NewRequest(context.Background(), http.MethodDelete, "/items/1", strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := req.URL.String(); got != "https://api.example.com/v1/items/1?key=k" {
		t.Errorf("URL = %q", got)
	}
	if req.Method != http.MethodDelete {
		t.Errorf("Method = %q", req.Method)
	}
	if req.GetBody == nil {
		t.Fatal("GetBody not set")
	}
	body, err := req.GetBody()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(body)
	if string(b) != `{"a":1}` {
		t.Errorf("GetBody = %q", b)
	}
}

func TestPathf(t *testing.T) {
	tests := []struct {
		got, want string
	}{
		{httpclient.Pathf("/users/%s", "a/b?c"), "/users/a%2Fb%3Fc"},
		{httpclient.Pathf("/users/%s/items/%d", "bob", 7), "/users/bob/items/7"},
		{httpclient.Pathf("/q/%s", "a b"), "/q/a%20b"},
		{httpclient.Pathf("/static"), "/static"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}
