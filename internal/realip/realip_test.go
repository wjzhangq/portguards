package realip

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	r, err := New([]string{"127.0.0.1", "10.1.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ remote, xff, want string }{
		{"203.0.113.5:1234", "", "203.0.113.5"},
		{"203.0.113.5:1234", "1.2.3.4", "203.0.113.5"},               // untrusted peer: header ignored
		{"127.0.0.1:1234", "198.51.100.7", "198.51.100.7"},           // trusted proxy
		{"127.0.0.1:1234", "6.6.6.6, 198.51.100.7", "198.51.100.7"},  // spoofed left entry ignored
		{"127.0.0.1:1234", "198.51.100.7, 10.1.2.3", "198.51.100.7"}, // chained trusted proxies
		{"127.0.0.1:1234", "garbage", "127.0.0.1"},
		{"127.0.0.1:1234", "", "127.0.0.1"},
		{"[::ffff:10.0.0.9]:80", "", "10.0.0.9"},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = c.remote
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := r.ClientIP(req); got != c.want {
			t.Errorf("%s / %q: got %s want %s", c.remote, c.xff, got, c.want)
		}
	}
	if _, err := New([]string{"nope"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestIsHTTPS(t *testing.T) {
	r, _ := New([]string{"127.0.0.1"})
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1:1"
	req.Header.Set("X-Forwarded-Proto", "https")
	if !r.IsHTTPS(req) {
		t.Fatal("trusted proxy https")
	}
	req.RemoteAddr = "8.8.8.8:1"
	if r.IsHTTPS(req) {
		t.Fatal("untrusted proto header must be ignored")
	}
	req.TLS = &tls.ConnectionState{}
	if !r.IsHTTPS(req) {
		t.Fatal("direct TLS")
	}
}
