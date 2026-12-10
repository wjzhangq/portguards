package selfservice

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/store"
)

func newAddrSvc(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(config.SelfService{}, st, nil, audit.New(st)), st
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestAddAddressValidation(t *testing.T) {
	s, _ := newAddrSvc(t)
	ctx := context.Background()
	a, err := s.AddAddress(ctx, "u1", "ip", " 10.0.0.1 ", "home")
	if err != nil || a.TargetValue != "10.0.0.1" || a.ID == 0 {
		t.Fatalf("ip: %+v %v", a, err)
	}
	m, err := s.AddAddress(ctx, "u1", "mac", "AA-BB-CC-DD-EE-FF", "")
	if err != nil || m.TargetValue != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("mac: %+v %v", m, err)
	}
	_, err = s.AddAddress(ctx, "u1", "mac", "aa:bb:cc:dd:ee:ff", "")
	wantCode(t, err, CodeConflict)
	for _, bad := range [][2]string{
		{"ip", "10.0.0.0/24"}, {"ip", "::1"}, {"ip", "nope"}, {"mac", "zz:bb:cc:dd:ee:ff"},
		{"host", "x"}, {"ip", ""},
	} {
		_, err := s.AddAddress(ctx, "u1", bad[0], bad[1], "")
		wantCode(t, err, CodeInvalid)
	}
	_, err = s.AddAddress(ctx, "u1", "ip", "10.0.0.2", strings.Repeat("地", 65))
	wantCode(t, err, CodeInvalid)

	if err := s.UpdateAddress(ctx, "u1", a.ID, "office"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, s.UpdateAddress(ctx, "u2", a.ID, "x"), CodeNotFound)
	wantCode(t, s.UpdateAddress(ctx, "u1", a.ID, strings.Repeat("x", 65)), CodeInvalid)
	wantCode(t, s.DeleteAddress(ctx, "u2", a.ID), CodeNotFound)
	if err := s.DeleteAddress(ctx, "u1", a.ID); err != nil {
		t.Fatal(err)
	}
}

func TestAddressesGroupsAccesses(t *testing.T) {
	s, st := newAddrSvc(t)
	ctx := context.Background()
	c := &store.Client{ClientIP: "10.9.9.9", MachineID: "m", Hostname: "web-01", Policy: []byte(`{}`),
		Interfaces: []byte(`[]`), Capabilities: []byte(`{}`), ProtectedPorts: []byte(`[]`)}
	if err := st.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	saved, err := s.AddAddress(ctx, "u1", "mac", "aa:bb:cc:dd:ee:ff", "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddAddress(ctx, "u1", "ip", "10.0.0.7", ""); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, a := range []store.Application{
		{Itcode: "u1", ClientID: c.ID, Port: 22, TargetType: "mac", TargetValue: "aa:bb:cc:dd:ee:ff"},
		{Itcode: "u1", ClientID: c.ID, Port: 80, TargetType: "mac", TargetValue: "aa:bb:cc:dd:ee:ff"},
		{Itcode: "u1", ClientID: c.ID, Port: 443, TargetType: "ip", TargetValue: "10.1.1.1"},
		{Itcode: "u2", ClientID: c.ID, Port: 8080, TargetType: "ip", TargetValue: "10.0.0.7"},
	} {
		a.CreatedAt, a.ExpiresAt = now, now.Add(time.Hour)
		if err := st.CreateApplication(ctx, &a); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.Addresses(ctx, "u1", "10.0.0.7")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Saved) != 2 || list.Saved[0].ID != saved.ID || len(list.Saved[0].Accesses) != 2 {
		t.Fatalf("saved: %+v", list.Saved)
	}
	if acc := list.Saved[0].Accesses[0]; acc.ServerName != "web-01" || acc.ClientIP != "10.9.9.9" {
		t.Fatalf("access: %+v", acc)
	}
	if len(list.Saved[1].Accesses) != 0 {
		t.Fatalf("other user's application leaked: %+v", list.Saved[1])
	}
	if len(list.Unsaved) != 1 || list.Unsaved[0].ID != 0 || list.Unsaved[0].TargetValue != "10.1.1.1" ||
		len(list.Unsaved[0].Accesses) != 1 || list.Unsaved[0].Accesses[0].Port != 443 {
		t.Fatalf("unsaved: %+v", list.Unsaved)
	}
}
