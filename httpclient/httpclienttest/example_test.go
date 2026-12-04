package httpclienttest_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
	"github.com/hay-kot/appkit/httpclient/httpclienttest"
)

type account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// exampleTB stands in for *testing.T, which an Example does not have. It runs
// cleanups when finish is called. Only Helper and Cleanup are used by New.
type exampleTB struct {
	testing.TB
	cleanups []func()
}

func (e *exampleTB) Helper()          {}
func (e *exampleTB) Cleanup(f func()) { e.cleanups = append(e.cleanups, f) }

func (e *exampleTB) finish() {
	for _, f := range e.cleanups {
		f()
	}
}

func ExampleNew() {
	t := &exampleTB{} // a real test passes its own *testing.T
	defer t.finish()
	c := httpclienttest.New(t, httpclienttest.JSON(http.StatusOK, account{ID: "a1", Name: "Checking"}))

	acc, err := c.GetJSON[account](context.Background(), "/accounts/a1")
	fmt.Println(acc.Name, err)
	// Output: Checking <nil>
}

func ExampleRespond() {
	t := &exampleTB{}
	defer t.finish()
	c := httpclienttest.New(t, httpclienttest.Respond(http.StatusNotFound, `{"message":"gone"}`))

	_, err := c.GetJSON[account](context.Background(), "/accounts/a1")
	fmt.Println(httpclient.IsStatus(err, http.StatusNotFound))
	// Output: true
}

func ExampleRecorder() {
	t := &exampleTB{}
	defer t.finish()
	var rec httpclienttest.Recorder
	c := httpclienttest.New(t,
		httpclienttest.JSON(http.StatusOK, account{ID: "a1"}),
		httpclient.WithMiddleware(rec.Middleware()),
	)

	_, _ = c.SendJSON[account](context.Background(), http.MethodPut, "/accounts/a1", account{Name: "Savings"})

	for _, req := range rec.Requests() {
		body, _ := io.ReadAll(req.Body)
		fmt.Println(req.Method, req.URL.Path, string(body))
	}
	// Output: PUT /accounts/a1 {"id":"","name":"Savings"}
}
