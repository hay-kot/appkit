package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// DefaultMaxBodySize is the largest success body that the JSON helpers
// decode unless [WithMaxBodySize] sets another limit.
const DefaultMaxBodySize = 10 << 20

// NoContent is the Out type for a call whose response body does not
// matter. The body is drained and closed without decoding.
type NoContent struct{}

// GetJSON sends a GET request for path and decodes the JSON response into a
// new Out. Per-call middleware follows the same rules as [Client.Do].
//
// A non-2xx response gives a *[StatusError], passed through the function
// set with [WithErrorFunc]. A transport error has its URL redacted with
// [RedactURL]. A body larger than the limit set with [WithMaxBodySize]
// gives a *[BodyTooLargeError]. A 204 response or an Out of [NoContent]
// returns the zero Out without decoding.
//
//	u, err := c.GetJSON[User](ctx, httpclient.Pathf("/users/%s", id))
func (c *Client) GetJSON[Out any](ctx context.Context, path string, mws ...Middleware) (Out, error) {
	return c.SendJSON[Out](ctx, http.MethodGet, path, nil, mws...)
}

// SendJSON sends a request with in as the body and decodes the JSON
// response into a new Out, with the same rules as [Client.GetJSON].
//
// The body depends on the type of in: nil sends no body; [url.Values] sends
// a form with Content-Type application/x-www-form-urlencoded; an [io.Reader]
// is sent as is, with no Content-Type; any other value is encoded as JSON
// with Content-Type application/json.
//
//	out, err := c.SendJSON[Item](ctx, http.MethodPost, "/items", in)
func (c *Client) SendJSON[Out any](ctx context.Context, method, path string, in any, mws ...Middleware) (Out, error) {
	var zero Out
	body, contentType, err := encodeBody(in)
	if err != nil {
		return zero, err
	}
	req, err := c.NewRequest(ctx, method, path, body)
	if err != nil {
		return zero, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := wrap(c.doer, mws).Do(req) //nolint:bodyclose // statusError and decode close it
	if err != nil {
		return zero, transportError(req, err)
	}
	if !isSuccess(resp.StatusCode) {
		return zero, c.statusError(resp)
	}
	return decode[Out](resp, c.maxBodySize)
}

func (c *Client) statusError(resp *http.Response) error {
	se := newStatusError(resp)
	if c.errorFunc != nil {
		if err := c.errorFunc(se); err != nil {
			return err
		}
	}
	return se
}

func encodeBody(in any) (io.Reader, string, error) {
	switch v := in.(type) {
	case nil:
		return nil, "", nil
	case url.Values:
		return strings.NewReader(v.Encode()), "application/x-www-form-urlencoded", nil
	case io.Reader:
		return v, "", nil
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return nil, "", fmt.Errorf("httpclient: encode request body: %w", err)
		}
		return bytes.NewReader(data), "application/json", nil
	}
}

// transportError returns err with no secret from req's URL in its text.
// A *url.Error already names the method and URL, so it only gets its URL
// redacted; other errors are wrapped with the method and redacted URL.
func transportError(req *http.Request, err error) error {
	if _, ok := err.(*url.Error); ok { //nolint:errorlint // only a top-level *url.Error prints its URL first
		return redactError(req, err)
	}
	return fmt.Errorf("httpclient: %s %s: %w", req.Method, RedactURL(req.URL), err)
}

// redactError returns err with the URL of a top-level *url.Error redacted.
// It returns a copy, because the caller of next.Do may still hold the
// original. Other errors are returned as they are.
func redactError(req *http.Request, err error) error {
	ue, ok := err.(*url.Error) //nolint:errorlint // see transportError
	if !ok {
		return err
	}
	redactedURL := RedactURL(req.URL)
	if u, perr := url.Parse(ue.URL); perr == nil {
		redactedURL = RedactURL(u)
	}
	return &url.Error{Op: ue.Op, URL: redactedURL, Err: ue.Err}
}

// DecodeJSON decodes r.Body into a fresh T and closes the body. Use as:
//
//	resp, err := client.Get(ctx, "/users/1")
//	if err != nil { return err }
//	u, err := httpclient.DecodeJSON[User](resp)
//
// A response with a status outside 200-299 is not decoded: DecodeJSON returns
// the zero T and a *[StatusError], as [CheckStatus] does. A body larger than
// [DefaultMaxBodySize] gives a *[BodyTooLargeError]. Prefer
// [Client.GetJSON] and [Client.SendJSON], which also apply the client's
// error function and body limit.
func DecodeJSON[T any](r *http.Response) (T, error) {
	if !isSuccess(r.StatusCode) {
		var zero T
		return zero, newStatusError(r)
	}
	return decode[T](r, DefaultMaxBodySize)
}

func decode[T any](resp *http.Response, limit int64) (T, error) {
	defer drainClose(resp.Body)
	var out T
	if _, ok := any(&out).(*NoContent); ok || resp.StatusCode == http.StatusNoContent {
		return out, nil
	}
	var r io.Reader = resp.Body
	if limit > 0 {
		r = &limitedReader{r: resp.Body, remaining: limit, limit: limit}
	}
	if err := json.NewDecoder(r).Decode(&out); err != nil {
		var zero T
		return zero, fmt.Errorf("httpclient: decode response: %w", err)
	}
	return out, nil
}

// limitedReader reads at most limit bytes from r and returns a
// *BodyTooLargeError when r has more, so a body over the limit fails
// instead of decoding a cut-off prefix.
type limitedReader struct {
	r         io.Reader
	remaining int64
	limit     int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.remaining <= 0 {
		var probe [1]byte
		n, err := l.r.Read(probe[:])
		if n > 0 {
			return 0, &BodyTooLargeError{Limit: l.limit}
		}
		return 0, err
	}
	if int64(len(p)) > l.remaining {
		p = p[:l.remaining]
	}
	n, err := l.r.Read(p)
	l.remaining -= int64(n)
	return n, err
}

// JSONBody marshals v and returns a reader suitable for the body parameter of
// Post/Put/Patch. Panics if v cannot be marshalled; marshal failures here
// typically indicate a programming bug, not a runtime condition.
func JSONBody(v any) *bytes.Reader {
	data, err := json.Marshal(v)
	if err != nil {
		panic("httpclient: failed to marshal JSON body: " + err.Error())
	}
	return bytes.NewReader(data)
}
