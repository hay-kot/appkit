package httpclient_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/hay-kot/appkit/httpclient"
)

type item struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func Example() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"))
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":7,"name":"widget"}`)
	}))
	defer srv.Close()

	client := httpclient.New(nil, srv.URL+"/v1",
		httpclient.BearerAuth(func() string { return "tok" }),
		httpclient.JSONContent(),
	)

	resp, err := client.Post(context.Background(), "/items", httpclient.JSONBody(item{Name: "widget"})) //nolint:bodyclose // DecodeJSON closes
	if err != nil {
		fmt.Println(err)
		return
	}
	got, err := httpclient.DecodeJSON[item](resp)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(got.ID, got.Name)
	// Output:
	// POST /v1/items Bearer tok application/json
	// 7 widget
}

func ExampleStatusError() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":"name taken"}`)
	}))
	defer srv.Close()

	client := httpclient.New(nil, srv.URL)
	resp, err := client.Get(context.Background(), "/items/7") //nolint:bodyclose // DecodeJSON closes
	if err != nil {
		fmt.Println(err)
		return
	}

	_, err = httpclient.DecodeJSON[item](resp)
	var se *httpclient.StatusError
	if errors.As(err, &se) {
		fmt.Println(se.StatusCode, string(se.Body))
	}
	fmt.Println(err)
	// Output:
	// 409 {"error":"name taken"}
	// httpclient: unexpected status 409 Conflict
}

func ExampleClient_Do() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(r.URL.Path, r.Header.Get("X-Tenant"), r.Header.Get("X-Trace"))
	}))
	defer srv.Close()

	client := httpclient.New(nil, srv.URL, httpclient.Header("X-Tenant", "default"))

	// Do does not join the base URL: build the full URL yourself.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/raw", nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	req.Header.Set("X-Trace", "abc")

	// Per-call middleware runs before the client's, so its X-Tenant wins.
	resp, err := client.Do(req, httpclient.Header("X-Tenant", "acme"))
	if err != nil {
		fmt.Println(err)
		return
	}
	_ = resp.Body.Close()
	// Output: /raw acme abc
}

func ExampleNew_baseQuery() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(r.URL.RawQuery)
	}))
	defer srv.Close()

	// Query parameters on the base URL go on every relative request.
	// A parameter that the path also sets keeps the path's value.
	client := httpclient.New(nil, srv.URL+"/api?api-version=2&format=json")

	for _, path := range []string{"/items", "/items?format=xml"} {
		resp, err := client.Get(context.Background(), path)
		if err != nil {
			fmt.Println(err)
			return
		}
		_ = resp.Body.Close()
	}
	// Output:
	// api-version=2&format=json
	// api-version=2&format=xml
}

func ExampleDoerFunc() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	logStatus := func(next httpclient.Doer) httpclient.Doer {
		return httpclient.DoerFunc(func(req *http.Request) (*http.Response, error) {
			resp, err := next.Do(req)
			if err == nil {
				fmt.Println(req.Method, req.URL.Path, resp.StatusCode)
			}
			return resp, err
		})
	}

	client := httpclient.New(nil, srv.URL, logStatus)
	resp, err := client.Delete(context.Background(), "/items/7")
	if err != nil {
		fmt.Println(err)
		return
	}
	_ = resp.Body.Close()
	// Output: DELETE /items/7 204
}
