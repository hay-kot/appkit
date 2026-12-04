package httpclient

import (
	"context"
	"io"
	"net/http"
	"time"
)

// DoerFunc lets a plain function satisfy [Doer].
type DoerFunc func(*http.Request) (*http.Response, error)

// Do implements [Doer].
func (f DoerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

// withHeader returns a copy of req with key set to value. The request a Doer
// receives belongs to the caller (see [http.RoundTripper]): setting headers on
// it in place leaks them back to the caller and races when the caller reuses
// one request across goroutines.
func withHeader(req *http.Request, key, value string) *http.Request {
	req = req.Clone(req.Context())
	req.Header.Set(key, value)
	return req
}

// hasHeader reports whether req already sets key. The header middlewares
// set only missing headers, so the value set closest to the caller wins: the
// request's own header, then per-call middleware, then the client's.
func hasHeader(req *http.Request, key string) bool {
	return len(req.Header.Values(key)) > 0
}

// BearerAuth returns a Middleware that sets `Authorization: Bearer <token>`
// on outgoing requests that have no Authorization header yet. Token is
// resolved per-request via the supplied function, so rotation is handled by
// returning a fresh value; empty strings are skipped so anonymous requests
// pass through. token is not called when the request already has an
// Authorization header.
func BearerAuth(token func() string) Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			if hasHeader(req, "Authorization") {
				return next.Do(req)
			}
			if t := token(); t != "" {
				req = withHeader(req, "Authorization", "Bearer "+t)
			}
			return next.Do(req)
		})
	}
}

// JSONContent returns a Middleware that sets `Content-Type: application/json`
// on requests that have a body and do not already specify a content type.
func JSONContent() Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			if req.Body != nil && req.Body != http.NoBody && !hasHeader(req, "Content-Type") {
				req = withHeader(req, "Content-Type", "application/json")
			}
			return next.Do(req)
		})
	}
}

// Header returns a Middleware that sets a static header on requests that do
// not set key yet. A value on the request itself, or from a Header
// middleware closer to the caller, is kept.
func Header(key, value string) Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			if hasHeader(req, key) {
				return next.Do(req)
			}
			return next.Do(withHeader(req, key, value))
		})
	}
}

// HeaderFunc returns a Middleware that sets key to value(req.Context()) on
// requests that do not set key yet. An empty value skips the header. Use it
// for values that change per request, such as a request ID from the context
// or the current tenant.
func HeaderFunc(key string, value func(ctx context.Context) string) Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			if hasHeader(req, key) {
				return next.Do(req)
			}
			if v := value(req.Context()); v != "" {
				req = withHeader(req, key, v)
			}
			return next.Do(req)
		})
	}
}

// BasicAuth returns a Middleware that sets HTTP Basic credentials on
// requests that have no Authorization header yet.
func BasicAuth(username, password string) Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			if hasHeader(req, "Authorization") {
				return next.Do(req)
			}
			req = req.Clone(req.Context())
			req.SetBasicAuth(username, password)
			return next.Do(req)
		})
	}
}

// UserAgent returns a Middleware that sets the User-Agent header on
// requests that do not set it yet.
func UserAgent(ua string) Middleware {
	return Header("User-Agent", ua)
}

// Timeout returns a Middleware that ends a request after d. The time covers
// the response body too: the deadline holds until the caller closes the
// body. A deadline already on the request context that is earlier than d
// still applies.
func Timeout(d time.Duration) Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			ctx, cancel := context.WithTimeout(req.Context(), d)
			resp, err := next.Do(req.WithContext(ctx))
			if err != nil {
				cancel()
				return resp, err
			}
			resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
			return resp, nil
		})
	}
}

type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelOnClose) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// Event describes one request for [Log].
type Event struct {
	Method   string
	URL      string        // redacted with [RedactURL]
	Status   int           // 0 on a transport error
	Err      error         // a *url.Error has its URL redacted
	Duration time.Duration // until the response headers arrived
}

// Log returns a Middleware that calls fn once for each request after the
// response headers arrive or the request fails. Adapt fn to the app's
// logger:
//
//	httpclient.Log(func(e httpclient.Event) {
//		slog.Info("http", "method", e.Method, "url", e.URL, "status", e.Status, "dur", e.Duration, "err", e.Err)
//	})
func Log(fn func(Event)) Middleware {
	return func(next Doer) Doer {
		return DoerFunc(func(req *http.Request) (*http.Response, error) {
			start := time.Now()
			resp, err := next.Do(req)
			e := Event{
				Method:   req.Method,
				URL:      RedactURL(req.URL),
				Err:      redactError(req, err),
				Duration: time.Since(start),
			}
			if resp != nil {
				e.Status = resp.StatusCode
			}
			fn(e)
			return resp, err
		})
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// AsTransport returns an [http.RoundTripper] that runs mws around next. A
// nil next means [http.DefaultTransport]. Middlewares on a Client run once
// per call; as a transport they run once for each redirect hop and can sit
// under other transport wrappers, such as otelhttp:
//
//	hc := &http.Client{Transport: httpclient.AsTransport(nil, httpclient.Log(logFn))}
//	c := httpclient.New(base, httpclient.WithHTTPClient(hc))
func AsTransport(next http.RoundTripper, mws ...Middleware) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	d := wrap(DoerFunc(next.RoundTrip), mws)
	return roundTripperFunc(d.Do)
}
