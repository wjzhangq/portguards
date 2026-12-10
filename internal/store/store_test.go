package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "sub", "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

var ctx = context.Background()

func TestOpenMigratesIdempotently(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	for i := 0; i < 2; i++ {
		s, err := Open(p)
		if err != nil {
			t.Fatal(err)
		}
		var mode string
		if err := s.DB.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			t.Fatalf("journal_mode=%q err=%v", mode, err)
		}
		s.Close()
	}
}

func TestUsers(t *testing.T) {
	s := openTest(t)
	if _, err := s.GetUser(ctx, "alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := s.CreateUser(ctx, "alice", false); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(ctx, "alice", false); !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
	if err := s.EnsureAdmin(ctx, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureAdmin(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	u, _ := s.GetUser(ctx, "alice")
	if !u.IsAdmin {
		t.Fatal("EnsureAdmin should promote existing user")
	}
	now := time.Now().Truncate(time.Second)
	if err := s.TouchLogin(ctx, "alice", now, "10.0.0.9"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAdmin(ctx, "alice", false); err != nil {
		t.Fatal(err)
	}
	u, _ = s.GetUser(ctx, "alice")
	if u.IsAdmin || !u.LastLoginAt.Equal(now) || u.LastLoginIP != "10.0.0.9" {
		t.Fatalf("user state wrong: %+v", u)
	}
	list, err := s.ListUsers(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v %v", list, err)
	}
	if err := s.DeleteUser(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUser(ctx, "alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestClientTokens(t *testing.T) {
	s := openTest(t)
	id, err := s.CreateClientToken(ctx, "prod", "hash1", "", "admin")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.ClientTokenByHash(ctx, "hash1")
	if err != nil || tok.ID != id || tok.Status != TokenEnabled {
		t.Fatalf("by hash: %+v %v", tok, err)
	}
	if err := s.SetClientTokenStatus(ctx, id, TokenRevoked); err != nil {
		t.Fatal(err)
	}
	if err := s.SetClientTokenStatus(ctx, id, TokenEnabled); !errors.Is(err, ErrConflict) {
		t.Fatalf("revoked token must not be re-enabled: %v", err)
	}
	if err := s.TouchClientToken(ctx, id, time.Now()); err != nil {
		t.Fatal(err)
	}
	list, _ := s.ListClientTokens(ctx)
	if len(list) != 1 || list[0].LastUsedAt.IsZero() {
		t.Fatalf("list: %+v", list)
	}
}
