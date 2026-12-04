package httpclient

import (
	"net/http"
	"testing"
	"time"
)

func TestNew_OwnsClientWithDefaultTimeout(t *testing.T) {
	c := New("https://h")
	if c.httpClient == http.DefaultClient {
		t.Fatal("New must not use http.DefaultClient")
	}
	if c.httpClient.Timeout != 30*time.Second {
		t.Errorf("Timeout = %v, want 30s", c.httpClient.Timeout)
	}
}
