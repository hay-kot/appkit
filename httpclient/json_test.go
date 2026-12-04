package httpclient_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
)

func TestClient_GetJSONDecodes(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/users/a%2Fb" {
			t.Errorf("got %s %s", r.Method, r.URL.EscapedPath())
		}
		_, _ = w.Write([]byte(`{"id":7,"name":"ada"}`))
	})
	c := httpclient.New(s.URL)

	u, err := c.GetJSON[user](context.Background(), httpclient.Pathf("/users/%s", "a/b"))
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != 7 || u.Name != "ada" {
		t.Errorf("got %+v", u)
	}
}

func TestClient_SendJSONBodies(t *testing.T) {
	type seen struct {
		ContentType string
		Body        string
	}
	var got seen
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = seen{r.Header.Get("Content-Type"), string(b)}
		_, _ = w.Write([]byte(`{}`))
	})
	c := httpclient.New(s.URL)
	ctx := context.Background()

	tests := []struct {
		name string
		in   any
		want seen
	}{
		{"nil", nil, seen{"", ""}},
		{"struct", user{ID: 1, Name: "x"}, seen{"application/json", `{"id":1,"name":"x"}`}},
		{"form", url.Values{"a": {"1"}}, seen{"application/x-www-form-urlencoded", "a=1"}},
		{"reader", strings.NewReader("raw"), seen{"", "raw"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := c.SendJSON[httpclient.NoContent](ctx, http.MethodPost, "/", tt.in); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestClient_SendJSONEncodeError(t *testing.T) {
	c := httpclient.New("http://example.invalid")
	_, err := c.SendJSON[user](context.Background(), http.MethodPost, "/", map[string]any{"f": func() {}})
	var ue *json.UnsupportedTypeError
	if !errors.As(err, &ue) {
		t.Errorf("want *json.UnsupportedTypeError, got %v", err)
	}
}

func TestClient_GetJSONStatusError(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no user"}`))
	})

	u, err := httpclient.New(s.URL).GetJSON[user](context.Background(), "/users/1")
	if !httpclient.IsStatus(err, http.StatusNotFound) {
		t.Fatalf("want 404 StatusError, got %v", err)
	}
	if u != (user{}) {
		t.Errorf("want zero value, got %+v", u)
	}
	if !strings.Contains(err.Error(), "GET "+s.URL+"/users/1: 404 Not Found: no user") {
		t.Errorf("Error() = %q", err.Error())
	}
}

type apiError struct {
	Code int
	Msg  string
	err  error
}

func (e *apiError) Error() string { return fmt.Sprintf("api %d: %s", e.Code, e.Msg) }
func (e *apiError) Unwrap() error { return e.err }

func TestWithErrorFunc(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"taken"}`))
	})
	c := httpclient.New(s.URL, httpclient.WithErrorFunc(func(se *httpclient.StatusError) error {
		return &apiError{Code: se.StatusCode, Msg: se.Message(), err: se}
	}))

	_, err := c.SendJSON[user](context.Background(), http.MethodPut, "/users/1", user{})
	var ae *apiError
	if !errors.As(err, &ae) || ae.Code != http.StatusConflict || ae.Msg != "taken" {
		t.Fatalf("want *apiError 409 taken, got %v", err)
	}
	if !httpclient.IsStatus(err, http.StatusConflict) {
		t.Error("IsStatus must see through the wrapped StatusError")
	}
}

func TestWithErrorFunc_NilKeepsStatusError(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})
	c := httpclient.New(s.URL, httpclient.WithErrorFunc(func(*httpclient.StatusError) error { return nil }))
	_, err := c.GetJSON[user](context.Background(), "/")
	if !httpclient.IsStatus(err, http.StatusBadRequest) {
		t.Errorf("want StatusError, got %v", err)
	}
}

func TestClient_GetJSONBodyLimit(t *testing.T) {
	body := `{"name":"` + strings.Repeat("x", 100) + `"}`
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	})
	ctx := context.Background()

	_, err := httpclient.New(s.URL, httpclient.WithMaxBodySize(50)).GetJSON[user](ctx, "/")
	var tooLarge *httpclient.BodyTooLargeError
	if !errors.As(err, &tooLarge) || tooLarge.Limit != 50 {
		t.Fatalf("want BodyTooLargeError{50}, got %v", err)
	}

	exact := int64(len(body))
	if _, err := httpclient.New(s.URL, httpclient.WithMaxBodySize(exact)).GetJSON[user](ctx, "/"); err != nil {
		t.Errorf("body of exactly the limit: %v", err)
	}
	if _, err := httpclient.New(s.URL, httpclient.WithMaxBodySize(0)).GetJSON[user](ctx, "/"); err != nil {
		t.Errorf("no limit: %v", err)
	}
}

func TestDecodeJSON_DefaultBodyLimit(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"name":"`))
		_, _ = w.Write([]byte(strings.Repeat("x", httpclient.DefaultMaxBodySize)))
		_, _ = w.Write([]byte(`"}`))
	})
	resp, err := httpclient.New(s.URL).Get(context.Background(), "/") //nolint:bodyclose // DecodeJSON closes
	if err != nil {
		t.Fatal(err)
	}
	_, err = httpclient.DecodeJSON[user](resp)
	var tooLarge *httpclient.BodyTooLargeError
	if !errors.As(err, &tooLarge) {
		t.Errorf("want BodyTooLargeError, got %v", err)
	}
}

func TestClient_NoContent(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/204" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte("not json"))
	})
	c := httpclient.New(s.URL)
	ctx := context.Background()

	if _, err := c.SendJSON[httpclient.NoContent](ctx, http.MethodDelete, "/text", nil); err != nil {
		t.Errorf("NoContent must not decode: %v", err)
	}
	if u, err := c.GetJSON[user](ctx, "/204"); err != nil || u != (user{}) {
		t.Errorf("204: got %+v, %v", u, err)
	}
	if _, err := c.GetJSON[user](ctx, "/text"); err == nil {
		t.Error("want decode error for a body that is not JSON")
	}
}

func TestClient_GetJSONTransportErrorIsRedacted(t *testing.T) {
	c := httpclient.New("http://127.0.0.1:1")
	_, err := c.GetJSON[user](context.Background(), "/x?token=hunter2")
	if err == nil {
		t.Fatal("want transport error")
	}
	var ue *url.Error
	if !errors.As(err, &ue) {
		t.Errorf("want *url.Error, got %T", err)
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("token in error: %v", err)
	}
}

func TestClient_GetJSONPerCallMiddleware(t *testing.T) {
	var got string
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Call")
		_, _ = w.Write([]byte(`{}`))
	})
	if _, err := httpclient.New(s.URL).GetJSON[user](context.Background(), "/", httpclient.Header("X-Call", "1")); err != nil {
		t.Fatal(err)
	}
	if got != "1" {
		t.Errorf("X-Call = %q", got)
	}
}

func TestTransportErrors_AreRedactedWithoutChangingTheOriginal(t *testing.T) {
	var logged error
	c := httpclient.New("http://127.0.0.1:1", httpclient.WithMiddleware(
		httpclient.Log(func(e httpclient.Event) { logged = e.Err }),
	))
	ctx := context.Background()

	_, err := c.Get(ctx, "/x?access_token=hunter2") //nolint:bodyclose // err path
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("verb method error = %v, want redacted", err)
	}
	if logged == nil || strings.Contains(logged.Error(), "hunter2") {
		t.Errorf("Log Event.Err = %v, want redacted", logged)
	}
	var ue *url.Error
	if !errors.As(logged, &ue) {
		t.Errorf("Log Event.Err = %T, want *url.Error", logged)
	}
}
