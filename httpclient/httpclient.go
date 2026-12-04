// Package httpclient wraps [net/http.Client] with a small, context-first API
// for calling HTTP APIs. A [Client] joins paths to a base URL and runs a
// middleware chain (auth, headers, [Retry], [Log], [Timeout]).
// [Client.GetJSON] and [Client.SendJSON] send a request, turn a non-2xx
// response into a *[StatusError], and decode the JSON body, with a body size
// limit. [SafeTransport] blocks dials to private and special-purpose
// addresses for URLs that come from users. It keeps net/http semantics:
// requests and responses are the stdlib types.
package httpclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
)

// Doer is the minimal interface needed to dispatch an HTTP request. Both
// [*http.Client] and middleware wrappers satisfy it.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Middleware wraps a Doer to inject behavior (auth, logging, retries, ...) on
// every request passing through it. Middlewares compose by wrapping: the first
// registered runs closest to the outer caller.
type Middleware func(Doer) Doer

// Client is an HTTP client with a base URL, a middleware chain, and shortcut
// methods for common verbs. It is safe for concurrent use once configured.
type Client struct {
	base string
	// query holds the base URL's query parameters, kept apart from base so
	// that paths join onto the base path, not onto the query string.
	query       url.Values
	doer        Doer
	httpClient  *http.Client
	mws         []Middleware
	errorFunc   func(*StatusError) error
	maxBodySize int64
}

// DefaultTimeout is the timeout of the *http.Client that [New] creates when
// no [WithHTTPClient] option is given.
const DefaultTimeout = 30 * time.Second

// Option configures a [Client] in [New].
type Option func(*Client)

// WithHTTPClient makes the Client send requests with hc. The Client uses hc
// as is and never changes it. A nil hc keeps the default.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.httpClient = hc }
}

// WithMiddleware adds mws to the Client's middleware chain. Middlewares run
// in the order given, across all WithMiddleware options; the first runs
// closest to the caller (outermost wrapper).
func WithMiddleware(mws ...Middleware) Option {
	return func(c *Client) { c.mws = append(c.mws, mws...) }
}

// WithErrorFunc sets fn to turn the *[StatusError] of a non-2xx response
// into an app error in [Client.GetJSON] and [Client.SendJSON]. Wrap se with
// %w so that [IsStatus] still matches. When fn returns nil, the call
// returns se.
func WithErrorFunc(fn func(se *StatusError) error) Option {
	return func(c *Client) { c.errorFunc = fn }
}

// WithMaxBodySize sets the largest success body that [Client.GetJSON] and
// [Client.SendJSON] decode. A larger body gives a *[BodyTooLargeError]. A
// zero or negative n removes the limit. The default is [DefaultMaxBodySize].
func WithMaxBodySize(n int64) Option {
	return func(c *Client) { c.maxBodySize = n }
}

// New returns a Client that joins baseURL with relative request paths.
// Query parameters on baseURL are added to every relative request; a
// parameter that the request path also sets keeps the path's value.
//
// Without [WithHTTPClient], the Client owns an *http.Client with
// [DefaultTimeout] and [http.DefaultTransport].
func New(baseURL string, opts ...Option) *Client {
	c := &Client{maxBodySize: DefaultMaxBodySize}
	for _, opt := range opts {
		opt(c)
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{Timeout: DefaultTimeout}
	}
	base, query := splitBaseQuery(baseURL)
	c.base = strings.TrimRight(base, "/")
	c.query = query
	c.doer = wrap(c.httpClient, c.mws)
	return c
}

// splitBaseQuery separates the query string from baseURL. It returns baseURL
// unchanged when the URL does not parse or has no query, so that URL errors
// still surface from the request, as they do for any other bad base.
func splitBaseQuery(baseURL string) (string, url.Values) {
	u, err := url.Parse(baseURL)
	if err != nil || u.RawQuery == "" {
		return baseURL, nil
	}
	base, _, _ := strings.Cut(baseURL, "?")
	return base, u.Query()
}

// Do sends req through the client's middleware chain, wrapped on the outside
// by any per-call middleware. Per-call middleware registered first runs
// closest to the caller, and all per-call middleware run before the chain
// configured on the client. Because [Header], [BearerAuth], and [JSONContent]
// set only missing headers, a header on req or from per-call middleware
// takes precedence over the same header from client middleware. A
// *url.Error from the transport has its URL redacted with [RedactURL].
func (c *Client) Do(req *http.Request, mws ...Middleware) (*http.Response, error) {
	resp, err := wrap(c.doer, mws).Do(req)
	return resp, redactError(req, err)
}

// Get issues a GET request to path (joined with the base URL if relative).
// Per-call middleware follows the same ordering rules as [Client.Do].
func (c *Client) Get(ctx context.Context, path string, mws ...Middleware) (*http.Response, error) {
	return c.do(ctx, http.MethodGet, path, nil, mws)
}

// Post issues a POST request with body.
func (c *Client) Post(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error) {
	return c.do(ctx, http.MethodPost, path, body, mws)
}

// Put issues a PUT request with body.
func (c *Client) Put(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error) {
	return c.do(ctx, http.MethodPut, path, body, mws)
}

// Patch issues a PATCH request with body.
func (c *Client) Patch(ctx context.Context, path string, body io.Reader, mws ...Middleware) (*http.Response, error) {
	return c.do(ctx, http.MethodPatch, path, body, mws)
}

// Delete issues a DELETE request.
func (c *Client) Delete(ctx context.Context, path string, mws ...Middleware) (*http.Response, error) {
	return c.do(ctx, http.MethodDelete, path, nil, mws)
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, mws []Middleware) (*http.Response, error) {
	req, err := c.NewRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	return c.Do(req, mws...)
}

// NewRequest returns a request for method and path, with path joined to the
// base URL as the verb methods do. Send it with [Client.Do]. When body is a
// *bytes.Buffer, *bytes.Reader, or *strings.Reader, the request has GetBody
// set, so [Retry] and redirects can send the body again.
func (c *Client) NewRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	return http.NewRequestWithContext(ctx, method, c.url(path), body)
}

// Pathf formats a path like [fmt.Sprintf] and escapes every argument whose
// type is string or a type defined on string, such as type UserID string,
// with [url.PathEscape] first, so an ID that contains "/" or "?" stays one
// path segment. Arguments of other types are formatted as they are.
//
//	httpclient.Pathf("/users/%s/repos", name)
func Pathf(format string, args ...any) string {
	escaped := make([]any, len(args))
	for i, arg := range args {
		if v := reflect.ValueOf(arg); v.Kind() == reflect.String {
			arg = url.PathEscape(v.String())
		}
		escaped[i] = arg
	}
	return fmt.Sprintf(format, escaped...)
}

// wrap applies mws to base in registration order: the first middleware is
// the outermost wrapper and runs closest to the caller. Returns base
// unchanged when mws is empty so the common zero-middleware case allocates
// nothing.
func wrap(base Doer, mws []Middleware) Doer {
	for i := len(mws) - 1; i >= 0; i-- {
		base = mws[i](base)
	}
	return base
}

// url joins the client's base with a request path. Absolute URLs (http://...
// or https://..., case-insensitive per RFC 3986) bypass the base so callers
// can occasionally reach other hosts without constructing a separate client.
func (c *Client) url(path string) string {
	if hasSchemePrefix(path, "http://") || hasSchemePrefix(path, "https://") {
		return path
	}
	joined := c.base
	if path != "" {
		joined += "/" + strings.TrimLeft(path, "/")
	}
	if len(c.query) == 0 {
		return joined
	}
	return mergeQuery(joined, c.query)
}

// mergeQuery adds each parameter of base to rawURL unless rawURL already sets
// it. A rawURL that does not parse is returned as is so the request reports
// the error.
func mergeQuery(rawURL string, base url.Values) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	for k, vs := range base {
		if !q.Has(k) {
			q[k] = vs
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// hasSchemePrefix reports whether s starts with scheme using ASCII
// case-insensitive matching, since URL schemes are case-insensitive.
func hasSchemePrefix(s, scheme string) bool {
	return len(s) >= len(scheme) && strings.EqualFold(s[:len(scheme)], scheme)
}
