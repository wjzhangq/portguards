package auth

import (
	"testing"
	"time"
)

func TestSessions(t *testing.T) {
	s := NewSessions(time.Hour)
	a := s.Create("alice", t0)
	b := s.Create("alice", t0)
	c := s.Create("bob", t0)
	if len(a.ID) < 32 || a.ID == b.ID || a.CSRF == "" || a.CSRF == a.ID {
		t.Fatalf("weak ids: %+v", a)
	}
	if got := s.Get(a.ID, t0.Add(30*time.Minute)); got == nil || got.Itcode != "alice" {
		t.Fatal("get")
	}
	if s.Get(a.ID, t0.Add(2*time.Hour)) != nil {
		t.Fatal("expired session must be gone")
	}
	if s.Get("nope", t0) != nil {
		t.Fatal("unknown")
	}
	s.DeleteUser("alice")
	if s.Get(b.ID, t0) != nil || s.Get(c.ID, t0) == nil {
		t.Fatal("DeleteUser")
	}
	s.Delete(c.ID)
	if s.Get(c.ID, t0) != nil {
		t.Fatal("Delete")
	}
}
