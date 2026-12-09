package auth

import (
	"errors"
	"testing"
	"time"
)

func newCodes() *Codes {
	return NewCodes(CodeOpts{Length: 6, TTL: 5 * time.Minute, Resend: time.Minute, MaxAttempts: 5,
		IPLimit: 3, IPWindow: 10 * time.Minute})
}

var t0 = time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)

func TestIssueAndVerify(t *testing.T) {
	c := newCodes()
	code, err := c.Issue("alice", "1.1.1.1", t0)
	if err != nil || len(code) != 6 {
		t.Fatalf("%q %v", code, err)
	}
	for _, ch := range code {
		if ch < '0' || ch > '9' {
			t.Fatalf("non-digit code %q", code)
		}
	}
	if err := c.Verify("alice", code, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify("alice", code, t0.Add(time.Minute)); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("code must be single use: %v", err)
	}
}

func TestResendInterval(t *testing.T) {
	c := newCodes()
	c.Issue("alice", "1.1.1.1", t0)
	_, err := c.Issue("alice", "1.1.1.1", t0.Add(30*time.Second))
	var tooSoon *TooSoonError
	if !errors.As(err, &tooSoon) || tooSoon.Wait != 30*time.Second {
		t.Fatalf("want TooSoon 30s, got %v", err)
	}
	if _, err := c.Issue("alice", "1.1.1.1", t0.Add(61*time.Second)); err != nil {
		t.Fatal(err)
	}
}

func TestExpiry(t *testing.T) {
	c := newCodes()
	code, _ := c.Issue("alice", "1.1.1.1", t0)
	if err := c.Verify("alice", code, t0.Add(6*time.Minute)); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("expired: %v", err)
	}
}

func TestMaxAttempts(t *testing.T) {
	c := newCodes()
	code, _ := c.Issue("alice", "1.1.1.1", t0)
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		if err := c.Verify("alice", wrong, t0); !errors.Is(err, ErrCodeInvalid) {
			t.Fatal(err)
		}
	}
	if err := c.Verify("alice", code, t0); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("code must be void after 5 failures: %v", err)
	}
}

func TestIPRateLimit(t *testing.T) {
	c := newCodes()
	for i, u := range []string{"a", "b", "c"} {
		if _, err := c.Issue(u, "9.9.9.9", t0.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Issue("d", "9.9.9.9", t0.Add(5*time.Second)); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want rate limited, got %v", err)
	}
	if _, err := c.Issue("d", "8.8.8.8", t0.Add(5*time.Second)); err != nil {
		t.Fatal("other IPs unaffected")
	}
	if _, err := c.Issue("d", "9.9.9.9", t0.Add(11*time.Minute)); err != nil {
		t.Fatalf("window should slide: %v", err)
	}
}

func TestCancel(t *testing.T) {
	c := newCodes()
	code, _ := c.Issue("alice", "1.1.1.1", t0)
	c.Cancel("alice")
	if err := c.Verify("alice", code, t0); !errors.Is(err, ErrCodeInvalid) {
		t.Fatal("cancelled code must not verify")
	}
	if _, err := c.Issue("alice", "1.1.1.1", t0); err != nil {
		t.Fatal("cancel (failed send) must allow immediate resend")
	}
}
