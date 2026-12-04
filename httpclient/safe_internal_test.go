package httpclient

import (
	"errors"
	"net/netip"
	"testing"
)

func TestSafeConfig_Check(t *testing.T) {
	def := safeConfig{ports: []uint16{80, 443}}
	tests := []struct {
		addr string
		ok   bool
	}{
		{"93.184.216.34:443", true},
		{"93.184.216.34:80", true},
		{"[2606:2800:220:1::]:443", true},
		{"93.184.216.34:22", false},
		{"127.0.0.1:80", false},
		{"10.1.2.3:443", false},
		{"172.20.0.1:443", false},
		{"192.168.1.1:80", false},
		{"169.254.169.254:80", false},
		{"100.64.0.1:80", false},
		{"0.0.0.0:80", false},
		{"[::1]:443", false},
		{"[::ffff:127.0.0.1]:80", false},
		{"[::ffff:10.0.0.1]:443", false},
		{"[fd00::1]:443", false},
		{"[fe80::1]:443", false},
		{"[64:ff9b::a00:1]:443", false},
		{"[2002:a00:1::]:443", false},
		{"[ff02::1]:443", false},
		{"[::1%lo0]:80", false},
		{"[fe80::1%en0]:443", false},
		{"[2606:2800:220:1::%en0]:443", false},
		{"[::7f00:1]:80", false},
		{"[::ffff:0:7f00:1]:80", false},
		{"[3fff::1]:80", false},
		{"[5f00::1]:80", false},
		{"[4000::1]:80", false},
	}
	for _, tt := range tests {
		err := def.check(tt.addr)
		if tt.ok && err != nil {
			t.Errorf("%s: want allowed, got %v", tt.addr, err)
		}
		if !tt.ok && !errors.Is(err, ErrDisallowedAddress) {
			t.Errorf("%s: want ErrDisallowedAddress, got %v", tt.addr, err)
		}
	}
}

func TestSafeConfig_AllowPrefixesOverridesBlocklist(t *testing.T) {
	c := safeConfig{ports: []uint16{80}, allow: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}}
	if err := c.check("10.0.0.5:80"); err != nil {
		t.Errorf("allowed prefix: %v", err)
	}
	if err := c.check("10.0.1.5:80"); err == nil {
		t.Error("outside the allowed prefix must stay blocked")
	}
	if err := c.check("10.0.0.5:8080"); err == nil {
		t.Error("an allowed prefix must not open other ports")
	}
}
