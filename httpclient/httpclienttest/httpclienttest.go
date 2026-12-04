// Package httpclienttest helps test code that uses [httpclient.Client].
package httpclienttest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
)

// New starts an [httptest.Server] for h, closes it when the test ends, and
// returns a Client for the server's URL. The Client uses the server's
// *http.Client unless opts set another one, and opts apply after that.
//
//	c := httpclienttest.New(t, httpclienttest.JSON(200, user))
func New(t testing.TB, h http.Handler, opts ...httpclient.Option) *httpclient.Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	all := append([]httpclient.Option{httpclient.WithHTTPClient(s.Client())}, opts...)
	return httpclient.New(s.URL, all...)
}

// Respond returns a handler that answers every request with status and
// body.
func Respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// JSON returns a handler that answers every request with status and v
// encoded as JSON, with Content-Type application/json. It panics when v
// cannot be encoded.
func JSON(status int, v any) http.HandlerFunc {
	data, err := json.Marshal(v)
	if err != nil {
		panic("httpclienttest: encode JSON: " + err.Error())
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(data)
	}
}

// Recorder keeps a copy of each request that passes through its
// middleware, body included. The zero value is ready to use, and it is safe
// for concurrent use.
//
//	var rec httpclienttest.Recorder
//	c := httpclienttest.New(t, h, httpclient.WithMiddleware(rec.Middleware()))
type Recorder struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   [][]byte
}

// Middleware returns the Middleware that records requests. It reads each
// request body and sends an identical body on, with GetBody set so that
// [httpclient.Retry] can send it again.
func (r *Recorder) Middleware() httpclient.Middleware {
	return func(next httpclient.Doer) httpclient.Doer {
		return httpclient.DoerFunc(func(req *http.Request) (*http.Response, error) {
			var body []byte
			if req.Body != nil && req.Body != http.NoBody {
				var err error
				body, err = io.ReadAll(req.Body)
				_ = req.Body.Close()
				if err != nil {
					return nil, err
				}
				req = req.Clone(req.Context())
				req.Body = io.NopCloser(bytes.NewReader(body))
				req.GetBody = func() (io.ReadCloser, error) {
					return io.NopCloser(bytes.NewReader(body)), nil
				}
			}
			r.mu.Lock()
			r.requests = append(r.requests, req.Clone(req.Context()))
			r.bodies = append(r.bodies, body)
			r.mu.Unlock()
			return next.Do(req)
		})
	}
}

// Requests returns copies of the recorded requests in the order they were
// sent. Each copy has a fresh body that can be read.
func (r *Recorder) Requests() []*http.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*http.Request, len(r.requests))
	for i, req := range r.requests {
		cp := req.Clone(req.Context())
		cp.Body = http.NoBody
		if r.bodies[i] != nil {
			cp.Body = io.NopCloser(bytes.NewReader(r.bodies[i]))
		}
		out[i] = cp
	}
	return out
}
