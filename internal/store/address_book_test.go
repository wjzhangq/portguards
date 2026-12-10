package store

import (
	"errors"
	"testing"
)

func TestAddressBookCRUD(t *testing.T) {
	s := openTest(t)
	a := &Address{Itcode: "u1", TargetType: "ip", TargetValue: "10.0.0.1", Label: "laptop"}
	if err := s.CreateAddress(ctx, a); err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || a.CreatedAt.IsZero() {
		t.Fatalf("id/created_at not set: %+v", a)
	}
	dup := &Address{Itcode: "u1", TargetType: "ip", TargetValue: "10.0.0.1"}
	if err := s.CreateAddress(ctx, dup); !errors.Is(err, ErrConflict) {
		t.Fatalf("dup: want ErrConflict, got %v", err)
	}
	other := &Address{Itcode: "u2", TargetType: "ip", TargetValue: "10.0.0.1"}
	if err := s.CreateAddress(ctx, other); err != nil {
		t.Fatalf("other user same value: %v", err)
	}
	mac := &Address{Itcode: "u1", TargetType: "mac", TargetValue: "aa:bb:cc:dd:ee:ff"}
	if err := s.CreateAddress(ctx, mac); err != nil {
		t.Fatal(err)
	}

	list, err := s.AddressesByUser(ctx, "u1")
	if err != nil || len(list) != 2 || list[0].ID != a.ID || list[1].ID != mac.ID {
		t.Fatalf("list: %+v %v", list, err)
	}
	got, err := s.AddressByID(ctx, "u1", a.ID)
	if err != nil || got.Label != "laptop" || got.TargetValue != "10.0.0.1" {
		t.Fatalf("by id: %+v %v", got, err)
	}
	if _, err := s.AddressByID(ctx, "u2", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross user: want ErrNotFound, got %v", err)
	}

	if err := s.UpdateAddressLabel(ctx, "u1", a.ID, "desk"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.AddressByID(ctx, "u1", a.ID); got.Label != "desk" {
		t.Fatalf("label not updated: %+v", got)
	}
	if err := s.UpdateAddressLabel(ctx, "u2", a.ID, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update cross user: %v", err)
	}
	if err := s.DeleteAddress(ctx, "u2", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete cross user: %v", err)
	}
	if err := s.DeleteAddress(ctx, "u1", a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAddressesByUser(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.AddressesByUser(ctx, "u1"); len(list) != 0 {
		t.Fatalf("u1 not cleared: %+v", list)
	}
	if list, _ := s.AddressesByUser(ctx, "u2"); len(list) != 1 {
		t.Fatalf("u2 affected: %+v", list)
	}
}

func TestClientTokenPlain(t *testing.T) {
	s := openTest(t)
	id, err := s.CreateClientToken(ctx, "n", "h1", "pgt_plain", "admin")
	if err != nil {
		t.Fatal(err)
	}
	ct, err := s.ClientTokenByID(ctx, id)
	if err != nil || ct.Plain != "pgt_plain" || !ct.Viewable {
		t.Fatalf("plain: %+v %v", ct, err)
	}
	old, err := s.CreateClientToken(ctx, "old", "h2", "", "admin")
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListClientTokens(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == old && (c.Plain != "" || c.Viewable) {
			t.Fatalf("old token viewable: %+v", c)
		}
	}
}
