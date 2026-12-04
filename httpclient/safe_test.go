package httpclient_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"testing"

	"github.com/hay-kot/appkit/httpclient"
)

func TestSafeTransport_BlocksLoopback(t *testing.T) {
	s := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {})
	u, _ := url.Parse(s.URL)
	_, portStr, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.ParseUint(portStr, 10, 16)

	blocked := &http.Client{Transport: httpclient.SafeTransport(httpclient.AllowPorts(uint16(port)))}
	_, err := httpclient.New(s.URL, httpclient.WithHTTPClient(blocked)).Get(context.Background(), "/") //nolint:bodyclose // err path
	var ae *httpclient.AddressError
	if !errors.As(err, &ae) || !errors.Is(err, httpclient.ErrDisallowedAddress) {
		t.Fatalf("want *AddressError, got %v", err)
	}
	if ae.Addr.Addr() != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("Addr = %v", ae.Addr)
	}

	defaultPorts := &http.Client{Transport: httpclient.SafeTransport(httpclient.AllowPrefixes(netip.MustParsePrefix("127.0.0.0/8")))}
	_, err = httpclient.New(s.URL, httpclient.WithHTTPClient(defaultPorts)).Get(context.Background(), "/") //nolint:bodyclose // err path
	if !errors.Is(err, httpclient.ErrDisallowedAddress) {
		t.Errorf("port %d must be blocked by default, got %v", port, err)
	}

	allowed := &http.Client{Transport: httpclient.SafeTransport(
		httpclient.AllowPorts(uint16(port)),
		httpclient.AllowPrefixes(netip.MustParsePrefix("127.0.0.0/8")),
	)}
	resp, err := httpclient.New(s.URL, httpclient.WithHTTPClient(allowed)).Get(context.Background(), "/")
	if err != nil {
		t.Fatalf("allowed loopback: %v", err)
	}
	_ = resp.Body.Close()
}

func TestSafeTransport_BlocksRedirectToPrivate(t *testing.T) {
	src := newEchoServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.1/", http.StatusFound)
	})
	u, _ := url.Parse(src.URL)
	_, portStr, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.ParseUint(portStr, 10, 16)

	hc := &http.Client{Transport: httpclient.SafeTransport(
		httpclient.AllowPorts(uint16(port), 80),
		httpclient.AllowPrefixes(netip.MustParsePrefix("127.0.0.1/32")),
	)}
	_, err := httpclient.New(src.URL, httpclient.WithHTTPClient(hc)).Get(context.Background(), "/") //nolint:bodyclose // err path
	if !errors.Is(err, httpclient.ErrDisallowedAddress) {
		t.Errorf("redirect to 10.0.0.1 must be blocked, got %v", err)
	}
}

func TestSafeTransport_NoProxy(t *testing.T) {
	if httpclient.SafeTransport().Proxy != nil {
		t.Error("Proxy must be nil")
	}
}
