package httpclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxErrorBody bounds the body kept in a [StatusError].
const maxErrorBody = 64 << 10

// maxDrain bounds the bytes read after a response is done with, so the
// transport can reuse the connection without a large or slow body blocking
// the caller.
const maxDrain = 64 << 10

// maxMessage bounds the text [StatusError.Message] takes from a body that is
// not JSON.
const maxMessage = 256

// StatusError is the error for a response whose status is not 2xx. Body
// holds up to the first 64 KiB of the response body, so callers can decode an
// API's error payload with [StatusError.DecodeBody].
type StatusError struct {
	Method     string
	URL        string // redacted with [RedactURL]
	StatusCode int
	Status     string // e.g. "404 Not Found"
	Header     http.Header
	Body       []byte
}

// Error returns "METHOD URL: STATUS" followed by ": MESSAGE" when
// [StatusError.Message] finds one.
func (e *StatusError) Error() string {
	var b strings.Builder
	b.WriteString("httpclient: ")
	if e.Method != "" {
		b.WriteString(e.Method)
		b.WriteByte(' ')
	}
	if e.URL != "" {
		b.WriteString(e.URL)
		b.WriteString(": ")
	}
	status := e.Status
	if status == "" {
		status = strconv.Itoa(e.StatusCode)
	}
	b.WriteString(status)
	if msg := e.Message(); msg != "" {
		b.WriteString(": ")
		b.WriteString(msg)
	}
	return b.String()
}

// Message returns a short human-readable message from Body. For a JSON
// object it returns the first non-empty string among "message", "error",
// "error.message", "detail", and "error_description". For a body that is not
// JSON it returns the first line of the body, cut to 256 bytes. It returns
// "" when it finds nothing.
func (e *StatusError) Message() string {
	body := bytes.TrimSpace(e.Body)
	if len(body) == 0 {
		return ""
	}
	if body[0] == '{' {
		return jsonMessage(body)
	}
	if body[0] == '[' || body[0] == '<' {
		return ""
	}
	line, _, _ := bytes.Cut(body, []byte("\n"))
	line = bytes.TrimSpace(line)
	if len(line) > maxMessage {
		line = line[:maxMessage]
	}
	return string(line)
}

func jsonMessage(body []byte) string {
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) != nil {
		return ""
	}
	str := func(raw json.RawMessage) string {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return ""
		}
		return strings.TrimSpace(s)
	}
	if s := str(obj["message"]); s != "" {
		return s
	}
	if raw, ok := obj["error"]; ok {
		if s := str(raw); s != "" {
			return s
		}
		var nested struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &nested) == nil && strings.TrimSpace(nested.Message) != "" {
			return strings.TrimSpace(nested.Message)
		}
	}
	if s := str(obj["detail"]); s != "" {
		return s
	}
	return str(obj["error_description"])
}

// DecodeBody unmarshals Body as JSON into v.
func (e *StatusError) DecodeBody(v any) error {
	return json.Unmarshal(e.Body, v)
}

// IsStatus reports whether err is or wraps a *[StatusError] with one of
// codes. With no codes it reports whether err wraps any *[StatusError].
func IsStatus(err error, codes ...int) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	if len(codes) == 0 {
		return true
	}
	for _, code := range codes {
		if se.StatusCode == code {
			return true
		}
	}
	return false
}

// CheckStatus returns nil for a 2xx response and leaves its body open. For
// any other status it reads up to 64 KiB of the body, closes it, and returns
// a *[StatusError].
func CheckStatus(resp *http.Response) error {
	if isSuccess(resp.StatusCode) {
		return nil
	}
	return newStatusError(resp)
}

func isSuccess(code int) bool { return code >= 200 && code <= 299 }

// newStatusError builds a *StatusError from resp and closes resp.Body.
func newStatusError(resp *http.Response) *StatusError {
	defer drainClose(resp.Body)
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	se := &StatusError{
		StatusCode: resp.StatusCode,
		Status:     resp.Status,
		Header:     resp.Header,
		Body:       body,
	}
	if req := resp.Request; req != nil {
		se.Method = req.Method
		if req.URL != nil {
			se.URL = RedactURL(req.URL)
		}
	}
	return se
}

// drainClose reads what is left of body, bounded, before it closes body.
// The transport reuses a connection only when the body reaches EOF before
// Close.
func drainClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrain))
	_ = body.Close()
}

// BodyTooLargeError is the error for a response body larger than the limit
// set with [WithMaxBodySize]. The body is not decoded in part.
type BodyTooLargeError struct {
	Limit int64
}

func (e *BodyTooLargeError) Error() string {
	return "httpclient: response body exceeds " + strconv.FormatInt(e.Limit, 10) + " bytes"
}

const redacted = "xxxxx"

// sensitiveQueryKeys holds query parameter names, lower case, whose values
// RedactURL masks.
var sensitiveQueryKeys = map[string]bool{
	"token":         true,
	"access_token":  true,
	"refresh_token": true,
	"id_token":      true,
	"api_key":       true,
	"apikey":        true,
	"key":           true,
	"password":      true,
	"secret":        true,
	"client_secret": true,
	"signature":     true,
	"sig":           true,
}

// RedactURL returns u as a string with the userinfo password and the values
// of token-like query parameters (token, access_token, refresh_token,
// id_token, api_key, apikey, key, password, secret, client_secret,
// signature, sig; case-insensitive) replaced with "xxxxx". It does not
// change u.
func RedactURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	if u.RawQuery == "" {
		return u.Redacted()
	}
	q := u.Query()
	changed := false
	for k, vs := range q {
		if !sensitiveQueryKeys[strings.ToLower(k)] {
			continue
		}
		for i := range vs {
			vs[i] = redacted
		}
		changed = true
	}
	if !changed {
		return u.Redacted()
	}
	cp := *u
	cp.RawQuery = q.Encode()
	return cp.Redacted()
}
