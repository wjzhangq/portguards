package store

import (
	"testing"
	"time"
)

func egressEv(kind, dst string, at time.Time) EgressEvent {
	ev := EgressEvent{Seq: 1, Kind: kind, Dst: dst, DPort: 443, Duration: 3600, At: at, ReceivedAt: at}
	if kind == "ssh_brute_force" {
		ev.DPort, ev.Count, ev.Duration = 22, 5, 0
	}
	return ev
}

func TestEgressEvents(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:11", ClientIP: "10.0.0.11", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	burst := 2 * time.Second
	brute := egressEv("ssh_brute_force", "203.0.113.5", base)
	brute.Seq = 41
	long := egressEv("long_conn", "198.51.100.10", base.Add(time.Minute))
	long.Seq = 42
	if err := s.AddEgressEvents(ctx, c.ID, []EgressEvent{brute, long}, 3, base, burst); err != nil {
		t.Fatal(err)
	}
	// a later chunk of the same report must not clear the overflow count
	cont := egressEv("long_conn", "198.51.100.11", base.Add(time.Second))
	cont.Seq = 43
	if err := s.AddEgressEvents(ctx, c.ID, []EgressEvent{cont}, 0, base.Add(time.Second), burst); err != nil {
		t.Fatal(err)
	}
	dropped, at, err := s.EgressOverflow(ctx, c.ID)
	if err != nil || dropped != 3 || !at.Equal(base) {
		t.Fatalf("overflow during burst: %d %v %v", dropped, at, err)
	}
	all, total, err := s.QueryEgressEvents(ctx, c.ID, EgressFilter{})
	if err != nil || total != 3 || len(all) != 3 || all[0].Dst != "198.51.100.10" || all[0].Duration != 3600 {
		t.Fatalf("query all: %+v %d %v", all, total, err)
	}
	if all[2].Kind != "ssh_brute_force" || all[2].Count != 5 || all[2].DPort != 22 {
		t.Fatalf("oldest: %+v", all[2])
	}
	hits, total, _ := s.QueryEgressEvents(ctx, c.ID, EgressFilter{Kind: "ssh_brute_force", Dst: "203.0.113.5"})
	if total != 1 || hits[0].Seq != 41 {
		t.Fatalf("filter: %+v %d", hits, total)
	}
	if _, total, _ = s.QueryEgressEvents(ctx, c.ID, EgressFilter{From: base.Add(30 * time.Second), Kind: "long_conn"}); total != 1 {
		t.Fatalf("time filter: %d", total)
	}
	if page, total, _ := s.QueryEgressEvents(ctx, c.ID, EgressFilter{Limit: 1, Offset: 1}); total != 3 || len(page) != 1 {
		t.Fatalf("page: %+v total %d", page, total)
	}
}

func TestEgressOverflowResetsAndPurges(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:12", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	burst := 2 * time.Second
	if err := s.AddEgressEvents(ctx, c.ID, []EgressEvent{egressEv("ssh_brute_force", "203.0.113.5", base)}, 3, base, burst); err != nil {
		t.Fatal(err)
	}
	later := base.Add(time.Hour)
	again := egressEv("ssh_brute_force", "203.0.113.5", later)
	again.Seq = 1 // seq restarts after a daemon restart and must still be stored
	if err := s.AddEgressEvents(ctx, c.ID, []EgressEvent{again}, 0, later, burst); err != nil {
		t.Fatal(err)
	}
	if dropped, _, _ := s.EgressOverflow(ctx, c.ID); dropped != 0 {
		t.Fatalf("overflow cleared: %d", dropped)
	}
	if _, total, _ := s.QueryEgressEvents(ctx, c.ID, EgressFilter{}); total != 2 {
		t.Fatalf("restarted seq collapsed: %d", total)
	}
	if n, err := s.PurgeEgressEvents(ctx, base.Add(time.Second)); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if _, total, _ := s.QueryEgressEvents(ctx, c.ID, EgressFilter{}); total != 1 {
		t.Fatalf("after purge: %d", total)
	}
	if err := s.AddEgressEvents(ctx, "agt_missing", nil, 1, base, burst); err != ErrNotFound {
		t.Fatalf("missing client: %v", err)
	}
}

func TestDeleteClientRemovesEgressEvents(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:13", Policy: []byte(`{}`)}
	s.CreateClient(ctx, c)
	now := time.Now().Truncate(time.Second)
	s.AddEgressEvents(ctx, c.ID, []EgressEvent{egressEv("long_conn", "198.51.100.10", now)}, 4, now, time.Second)
	if err := s.DeleteClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := s.QueryEgressEvents(ctx, c.ID, EgressFilter{}); total != 0 {
		t.Fatalf("events left: %d", total)
	}
	if dropped, _, _ := s.EgressOverflow(ctx, c.ID); dropped != 0 {
		t.Fatalf("overflow left: %d", dropped)
	}
}
