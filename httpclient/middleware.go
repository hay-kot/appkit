package httpclient

import "net/http"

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
