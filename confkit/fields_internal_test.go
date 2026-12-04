package confkit

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestSplitWords(t *testing.T) {
	tests := map[string][]string{
		"Host":           {"Host"},
		"DBHost":         {"DB", "Host"},
		"APIKey":         {"API", "Key"},
		"IssuerURL":      {"Issuer", "URL"},
		"SSLMode":        {"SSL", "Mode"},
		"HTTP2Port":      {"HTTP2", "Port"},
		"UserinfoClaims": {"Userinfo", "Claims"},
		"UserInfoClaims": {"User", "Info", "Claims"},
		"ID":             {"ID"},
		"IDs":            {"IDs"},
		"UserIDs":        {"User", "IDs"},
		"RedirectURIs":   {"Redirect", "URIs"},
		"PRs":            {"PRs"},
		"IDsAllowed":     {"IDs", "Allowed"},
		"URLs2":          {"URLs2"},
		"DNSServer":      {"DNS", "Server"},
		"APISecret":      {"API", "Secret"},
		"OAuthClient":    {"O", "Auth", "Client"},
		"GitHub":         {"Git", "Hub"},
	}
	for in, want := range tests {
		if got := splitWords(in); !slices.Equal(got, want) {
			t.Errorf("splitWords(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSetString(t *testing.T) {
	type named string
	tests := []struct {
		in   string
		ptr  any
		want any
	}{
		{"abc", new(string), "abc"},
		{"prod", new(named), named("prod")},
		{"true", new(bool), true},
		{"-42", new(int8), int8(-42)},
		{"7", new(uint16), uint16(7)},
		{"0.5", new(float64), 0.5},
		{"5s", new(time.Duration), 5 * time.Second},
		{"2026-12-03T00:00:00Z", new(time.Time), time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)},
		{"raw", new([]byte), []byte("raw")},
	}
	for _, tt := range tests {
		v := reflect.ValueOf(tt.ptr).Elem()
		if err := setString(v, tt.in); err != nil {
			t.Errorf("setString(%q into %s): %v", tt.in, v.Type(), err)
			continue
		}
		if !reflect.DeepEqual(v.Interface(), tt.want) {
			t.Errorf("setString(%q into %s) = %v, want %v", tt.in, v.Type(), v.Interface(), tt.want)
		}
	}
}

func TestSetStringErrorsDropStrconvWrapper(t *testing.T) {
	var n int
	err := setString(reflect.ValueOf(&n).Elem(), "abc")
	if err == nil || err.Error() != "invalid syntax" {
		t.Fatalf("got %v, want invalid syntax", err)
	}
}

func TestClassify(t *testing.T) {
	type inner struct{ A int }
	tests := []struct {
		v    any
		want kind
	}{
		{"", kindScalar},
		{new(int), kindScalar},
		{time.Time{}, kindScalar},
		{[]string{}, kindList},
		{map[string]int{}, kindList},
		{[]inner{}, kindFileOnly},
		{map[string]inner{}, kindFileOnly},
		{inner{}, kindBranch},
		{&inner{}, kindBranch},
		{func() {}, kindInvalid},
		{make(chan int), kindInvalid},
		{map[*string]int{}, kindInvalid},
	}
	for _, tt := range tests {
		if got := classify(reflect.TypeOf(tt.v)); got != tt.want {
			t.Errorf("classify(%T) = %d, want %d", tt.v, got, tt.want)
		}
	}
}
