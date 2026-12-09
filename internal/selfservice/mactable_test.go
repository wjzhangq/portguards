package selfservice

import (
	"testing"
	"time"
)

func TestMacTable(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	m := NewMacTable(7 * 24 * time.Hour)
	if _, ok := m.Lookup("10.0.0.8", now); ok {
		t.Fatal("empty table")
	}
	m.Observe("10.0.0.8", "AA:BB:CC:DD:EE:01", now.Add(-time.Hour))
	m.Observe("10.0.0.8", "aa:bb:cc:dd:ee:02", now.Add(-2*time.Hour)) // older: ignored
	m.Observe("10.0.0.8", "", now)                                    // null mac: ignored
	if mac, ok := m.Lookup("10.0.0.8", now); !ok || mac != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("lookup %q %v", mac, ok)
	}
	m.Observe("10.0.0.8", "aa:bb:cc:dd:ee:03", now.Add(-time.Minute))
	if mac, _ := m.Lookup("10.0.0.8", now); mac != "aa:bb:cc:dd:ee:03" {
		t.Fatalf("newer mac must win: %q", mac)
	}
	later := now.Add(8 * 24 * time.Hour)
	if _, ok := m.Lookup("10.0.0.8", later); ok {
		t.Fatal("stale entry must not be returned")
	}
	m.Sweep(later)
	if m.Len() != 0 {
		t.Fatal("sweep must drop stale entries")
	}
	m.Observe("10.0.0.9", "not-a-mac", now)
	if m.Len() != 0 {
		t.Fatal("invalid mac must be ignored")
	}
}
