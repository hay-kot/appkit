package httpclient_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
)

func TestDecodeJSON_NonSuccessStatusReturnsStatusError(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusInternalServerError, http.StatusMultipleChoices} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(`{"id":1,"name":"from error body"}`))
			})
			resp, err := httpclient.New(nil, s.URL).Get(context.Background(), "/") //nolint:bodyclose // DecodeJSON closes
			if err != nil {
				t.Fatal(err)
			}

			u, err := httpclient.DecodeJSON[user](resp)
			var se *httpclient.StatusError
			if !errors.As(err, &se) {
				t.Fatalf("want *StatusError, got %v (decoded %+v)", err, u)
			}
			if se.StatusCode != code {
				t.Errorf("StatusCode = %d, want %d", se.StatusCode, code)
			}
			if !strings.Contains(string(se.Body), "from error body") {
				t.Errorf("Body = %q, want the response body", se.Body)
			}
			if u != (user{}) {
				t.Errorf("want zero value on status error, got %+v", u)
			}
		})
	}
}

func TestDecodeJSON_SuccessStatusesDecode(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":2}`))
	})
	resp, err := httpclient.New(nil, s.URL).Get(context.Background(), "/") //nolint:bodyclose // DecodeJSON closes
	if err != nil {
		t.Fatal(err)
	}
	if u, err := httpclient.DecodeJSON[user](resp); err != nil || u.ID != 2 {
		t.Errorf("got %+v, %v", u, err)
	}
}
