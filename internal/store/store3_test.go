package store

import (
	"testing"
	"time"
)

func TestStats(t *testing.T) {
	s := openTest(t)
	base := time.Unix(1_700_000_000, 0)
	rows := []StatRow{
		{ClientID: "c1", Port: 80, TS: base, BootID: "b", Allowed: 10},
		{ClientID: "c1", Port: 80, TS: base.Add(time.Minute), BootID: "b", Allowed: 20},
		{ClientID: "c1", Port: 81, TS: base.Add(time.Minute), BootID: "b", Allowed: 5},
	}
	if err := s.InsertStats(ctx, rows); err != nil {
		t.Fatal(err)
	}
	got, err := s.QueryStats(ctx, "c1", 80, base, base.Add(time.Hour))
	if err != nil || len(got) != 2 || got[1].Allowed != 20 {
		t.Fatalf("%+v %v", got, err)
	}
	all, _ := s.QueryStats(ctx, "c1", 0, time.Time{}, time.Time{})
	if len(all) != 3 {
		t.Fatalf("port=0 should mean all ports: %d", len(all))
	}
	n, err := s.PurgeStats(ctx, base.Add(30*time.Second))
	if err != nil || n != 1 {
		t.Fatalf("purge %d %v", n, err)
	}
}

func TestAudit(t *testing.T) {
	s := openTest(t)
	base := time.Unix(1_700_000_000, 0)
	for i, a := range []AuditLog{
		{TS: base, Actor: "admin", ClientID: "c1", Action: "list_add", Detail: []byte(`{"x":1}`), OK: true},
		{TS: base.Add(time.Minute), Actor: "client:10.0.0.5", ClientID: "c1", Action: "op", OK: false},
		{TS: base.Add(2 * time.Minute), Actor: "bob", Action: "login", OK: true},
	} {
		if err := s.InsertAudit(ctx, &a); err != nil || a.ID == 0 {
			t.Fatalf("%d: %v", i, err)
		}
	}
	res, total, err := s.QueryAudit(ctx, AuditFilter{ClientID: "c1", Limit: 10})
	if err != nil || total != 2 || len(res) != 2 || res[0].Action != "op" {
		t.Fatalf("by client (newest first): %+v total=%d %v", res, total, err)
	}
	res, total, _ = s.QueryAudit(ctx, AuditFilter{Actor: "bob"})
	if total != 1 || res[0].Action != "login" {
		t.Fatalf("by actor: %+v", res)
	}
	res, total, _ = s.QueryAudit(ctx, AuditFilter{From: base.Add(30 * time.Second), To: base.Add(90 * time.Second)})
	if total != 1 || res[0].Actor != "client:10.0.0.5" {
		t.Fatalf("by time: %+v", res)
	}
	res, total, _ = s.QueryAudit(ctx, AuditFilter{Limit: 1, Offset: 1})
	if total != 3 || len(res) != 1 || res[0].Action != "op" {
		t.Fatalf("paging: %+v", res)
	}
}
