package httpclient_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
)

func TestStatusError_Message(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"empty", "", ""},
		{"message", `{"message":"bad id"}`, "bad id"},
		{"error string", `{"error":"forbidden"}`, "forbidden"},
		{"error object", `{"error":{"code":7,"message":"quota"}}`, "quota"},
		{"detail", `{"detail":"not here"}`, "not here"},
		{"error_description", `{"error_description":"expired"}`, "expired"},
		{"message wins over error", `{"error":"e","message":"m"}`, "m"},
		{"json without message", `{"code":1}`, ""},
		{"json array", `[1,2]`, ""},
		{"html", "<html>oops</html>", ""},
		{"plain text first line", "upstream down\nmore", "upstream down"},
		{"plain text cut", strings.Repeat("a", 300), strings.Repeat("a", 256)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			se := &httpclient.StatusError{Body: []byte(tt.body)}
			if got := se.Message(); got != tt.want {
				t.Errorf("Message() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStatusError_Error(t *testing.T) {
	se := &httpclient.StatusError{
		Method:     http.MethodGet,
		URL:        "https://h/x",
		StatusCode: 404,
		Status:     "404 Not Found",
		Body:       []byte(`{"message":"no such user"}`),
	}
	want := "httpclient: GET https://h/x: 404 Not Found: no such user"
	if got := se.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	bare := &httpclient.StatusError{StatusCode: 500}
	if got := bare.Error(); got != "httpclient: 500" {
		t.Errorf("Error() = %q", got)
	}
}

func TestStatusError_DecodeBody(t *testing.T) {
	se := &httpclient.StatusError{Body: []byte(`{"data":{"name":"required"}}`)}
	var v struct {
		Data map[string]string `json:"data"`
	}
	if err := se.DecodeBody(&v); err != nil {
		t.Fatal(err)
	}
	if v.Data["name"] != "required" {
		t.Errorf("got %+v", v)
	}
}

func TestIsStatus(t *testing.T) {
	se := &httpclient.StatusError{StatusCode: 404}
	wrapped := fmt.Errorf("lookup: %w", se)

	if !httpclient.IsStatus(wrapped, 404) {
		t.Error("want match on wrapped 404")
	}
	if !httpclient.IsStatus(wrapped, 400, 404) {
		t.Error("want match on any listed code")
	}
	if httpclient.IsStatus(wrapped, 500) {
		t.Error("want no match on 500")
	}
	if !httpclient.IsStatus(wrapped) {
		t.Error("want match with no codes")
	}
	if httpclient.IsStatus(errors.New("x")) || httpclient.IsStatus(nil) {
		t.Error("want no match on a non-status error")
	}
}

func TestCheckStatus(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3")
		if r.URL.Path == "/ok" {
			_, _ = w.Write([]byte("fine"))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	c := httpclient.New(s.URL)
	ctx := context.Background()

	resp, err := c.Get(ctx, "/ok")
	if err != nil {
		t.Fatal(err)
	}
	if err := httpclient.CheckStatus(resp); err != nil {
		t.Fatalf("CheckStatus(200) = %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(body) != "fine" {
		t.Errorf("2xx body = %q, want it left unread", body)
	}

	resp, err = c.Get(ctx, "/busy?token=abc&page=2") //nolint:bodyclose // CheckStatus closes
	if err != nil {
		t.Fatal(err)
	}
	err = httpclient.CheckStatus(resp)
	var se *httpclient.StatusError
	if !errors.As(err, &se) {
		t.Fatalf("want *StatusError, got %v", err)
	}
	if se.Method != http.MethodGet || se.StatusCode != http.StatusTooManyRequests {
		t.Errorf("got %s %d", se.Method, se.StatusCode)
	}
	if strings.Contains(se.URL, "abc") || !strings.Contains(se.URL, "page=2") {
		t.Errorf("URL = %q, want token redacted and page kept", se.URL)
	}
	if se.Header.Get("Retry-After") != "3" {
		t.Errorf("Header not kept: %v", se.Header)
	}
	if se.Message() != "slow down" {
		t.Errorf("Message() = %q", se.Message())
	}
}

func TestStatusError_BodyKeeps64KiB(t *testing.T) {
	big := strings.Repeat("x", 100<<10)
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(big))
	})
	resp, err := httpclient.New(s.URL).Get(context.Background(), "/") //nolint:bodyclose // CheckStatus closes
	if err != nil {
		t.Fatal(err)
	}
	var se *httpclient.StatusError
	if !errors.As(httpclient.CheckStatus(resp), &se) {
		t.Fatal("want *StatusError")
	}
	if len(se.Body) != 64<<10 {
		t.Errorf("len(Body) = %d, want %d", len(se.Body), 64<<10)
	}
}

func TestRedactURL(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"https://h/p", "https://h/p"},
		{"https://h/p?page=1", "https://h/p?page=1"},
		{"https://h/p?page=1&api_key=s3", "https://h/p?page=1&api_key=xxxxx"},
		{"https://h/p?Token=a&token=b", "https://h/p?Token=xxxxx&token=xxxxx"},
		{"https://u:pw@h/p", "https://xxxxx@h/p"},
		{"https://ghp_token@h/p", "https://xxxxx@h/p"},
		{"https://h/p?token=s3cr3t;v=1", "https://h/p?token=xxxxx;v=1"},
		{"https://h/p?api_key=s3cr3t%zz&page=2", "https://h/p?api_key=xxxxx&page=2"},
		{"https://h/p?%zz=1&key=k", "https://h/p?%zz=1&key=xxxxx"},
		{"https://h/p?b=2&token&a=1", "https://h/p?b=2&token&a=1"},
	}
	for _, tt := range tests {
		u, err := url.Parse(tt.in)
		if err != nil {
			t.Fatal(err)
		}
		if got := httpclient.RedactURL(u); got != tt.want {
			t.Errorf("RedactURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
		if u.String() != tt.in {
			t.Errorf("RedactURL changed its input to %q", u.String())
		}
	}
	if httpclient.RedactURL(nil) != "" {
		t.Error("RedactURL(nil) want empty")
	}
}

func TestBodyTooLargeError(t *testing.T) {
	err := &httpclient.BodyTooLargeError{Limit: 10}
	if err.Error() != "httpclient: response body exceeds 10 bytes" {
		t.Errorf("Error() = %q", err.Error())
	}
}
