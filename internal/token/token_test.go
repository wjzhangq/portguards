package token

import (
	"strings"
	"testing"
)

func TestNewAndHash(t *testing.T) {
	a, b := New(), New()
	if !strings.HasPrefix(a, "sk_") || len(a) < 40 || a == b {
		t.Fatalf("%q %q", a, b)
	}
	if Hash(a) == Hash(b) || len(Hash(a)) != 64 || Hash(a) != Hash(a) {
		t.Fatal("hash")
	}
	if got, ok := Bearer("Bearer " + a); !ok || got != a {
		t.Fatal("bearer")
	}
	for _, h := range []string{"", "Basic x", "Bearer ", "bearer"} {
		if _, ok := Bearer(h); ok {
			t.Errorf("%q should not parse", h)
		}
	}
}
