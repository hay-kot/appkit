package httpclient_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/hay-kot/appkit/httpclient"
	"github.com/hay-kot/appkit/retry"
)

type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// APIError is an app's own error type, built from a *httpclient.StatusError.
type APIError struct {
	StatusCode int
	Message    string
	cause      error
}

func (e *APIError) Error() string { return fmt.Sprintf("api: %d %s", e.StatusCode, e.Message) }
func (e *APIError) Unwrap() error { return e.cause }

func exampleServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "acc 1" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"account not found"}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":%q,"name":"Checking"}`, r.PathValue("id"))
	})
	mux.HandleFunc("PUT /api/v1/accounts/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"acc 1","name":"Savings"}`))
	})
	return httptest.NewServer(mux)
}

func Example() {
	srv := exampleServer()
	defer srv.Close()

	c := httpclient.New(srv.URL,
		httpclient.WithMiddleware(
			httpclient.UserAgent("example/1"),
			httpclient.BearerAuth(func() string { return "token" }),
			httpclient.Retry(httpclient.RetryBackoff(retry.Constant(10*time.Millisecond))),
		),
		httpclient.WithErrorFunc(func(se *httpclient.StatusError) error {
			return &APIError{StatusCode: se.StatusCode, Message: se.Message(), cause: se}
		}),
	)
	ctx := context.Background()

	acc, err := c.GetJSON[Account](ctx, httpclient.Pathf("/api/v1/accounts/%s", "acc 1"))
	fmt.Println(acc.Name, err)

	acc, err = c.SendJSON[Account](ctx, http.MethodPut, httpclient.Pathf("/api/v1/accounts/%s", "acc 1"), Account{Name: "Savings"})
	fmt.Println(acc.Name, err)

	_, err = c.GetJSON[Account](ctx, httpclient.Pathf("/api/v1/accounts/%s", "missing"))
	var apiErr *APIError
	fmt.Println(errors.As(err, &apiErr), apiErr.Message, httpclient.IsStatus(err, http.StatusNotFound))
	// Output:
	// Checking <nil>
	// Savings <nil>
	// true account not found true
}

func ExamplePathf() {
	fmt.Println(httpclient.Pathf("/repos/%s/issues/%d", "hay-kot/appkit", 3))
	// Output: /repos/hay-kot%2Fappkit/issues/3
}
