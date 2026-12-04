package httpclienttest_test

import (
	"context"
	"io"
	"net/http"
	"sync"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
	"github.com/hay-kot/appkit/httpclient/httpclienttest"
)

type item struct {
	ID int `json:"id"`
}

func TestNew_JSON(t *testing.T) {
	c := httpclienttest.New(t, httpclienttest.JSON(http.StatusOK, item{ID: 3}))
	got, err := c.GetJSON[item](context.Background(), "/items/3")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 3 {
		t.Errorf("got %+v", got)
	}
}

func TestNew_Respond(t *testing.T) {
	c := httpclienttest.New(t, httpclienttest.Respond(http.StatusNotFound, `{"message":"gone"}`))
	_, err := c.GetJSON[item](context.Background(), "/")
	if !httpclient.IsStatus(err, http.StatusNotFound) {
		t.Errorf("want 404, got %v", err)
	}
}

func TestNew_OptionsApply(t *testing.T) {
	var got string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.UserAgent() })
	c := httpclienttest.New(t, h, httpclient.WithMiddleware(httpclient.UserAgent("test/1")))
	resp, err := c.Get(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got != "test/1" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestRecorder(t *testing.T) {
	var serverSaw []string
	var mu sync.Mutex
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		serverSaw = append(serverSaw, string(b))
		mu.Unlock()
	})
	var rec httpclienttest.Recorder
	c := httpclienttest.New(t, h, httpclient.WithMiddleware(rec.Middleware()))
	ctx := context.Background()

	if _, err := c.SendJSON[httpclient.NoContent](ctx, http.MethodPost, "/a", item{ID: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetJSON[httpclient.NoContent](ctx, "/b"); err != nil {
		t.Fatal(err)
	}

	reqs := rec.Requests()
	if len(reqs) != 2 {
		t.Fatalf("got %d requests", len(reqs))
	}
	if reqs[0].Method != http.MethodPost || reqs[0].URL.Path != "/a" || reqs[0].Header.Get("Content-Type") != "application/json" {
		t.Errorf("first = %s %s %v", reqs[0].Method, reqs[0].URL.Path, reqs[0].Header)
	}
	for range 2 {
		b, _ := io.ReadAll(rec.Requests()[0].Body)
		if string(b) != `{"id":1}` {
			t.Errorf("recorded body = %q", b)
		}
	}
	if b, _ := io.ReadAll(reqs[1].Body); len(b) != 0 {
		t.Errorf("GET body = %q", b)
	}
	if len(serverSaw) != 2 || serverSaw[0] != `{"id":1}` {
		t.Errorf("server saw %q, want the body passed on", serverSaw)
	}
}
