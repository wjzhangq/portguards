package store

import (
	"testing"
	"time"
)

func accessEv(ip string, at time.Time) AccessEvent {
	return AccessEvent{Port: 80, Kind: "blacklist_drop", IP: ip, MAC: "aa:bb:cc:dd:ee:ff", Samples: 2,
		SampleRate: 5, FirstSeen: at, LastSeen: at, ReceivedAt: at}
}

func TestAccessEvents(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:03", ClientIP: "10.0.0.5", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	burst := 2 * time.Second
	miss := accessEv("5.6.7.8", base.Add(time.Minute))
	miss.Port, miss.Kind, miss.MAC, miss.Samples = 22, "whitelist_miss", "", 3
	if err := s.AddAccessEvents(ctx, c.ID, []AccessEvent{accessEv("1.2.3.4", base), miss}, 12, base, burst); err != nil {
		t.Fatal(err)
	}
	// a later chunk of the same report must not clear the overflow count
	cont := accessEv("9.9.9.9", base.Add(time.Second))
	if err := s.AddAccessEvents(ctx, c.ID, []AccessEvent{cont}, 0, base.Add(time.Second), burst); err != nil {
		t.Fatal(err)
	}
	dropped, at, err := s.AccessOverflow(ctx, c.ID)
	if err != nil || dropped != 12 || !at.Equal(base) {
		t.Fatalf("overflow during burst: %d %v %v", dropped, at, err)
	}
	all, total, err := s.QueryAccessEvents(ctx, c.ID, AccessFilter{})
	if err != nil || total != 3 || len(all) != 3 || all[0].IP != "5.6.7.8" || all[0].MAC != "" || all[2].Samples != 2 {
		t.Fatalf("query all: %+v %d %v", all, total, err)
	}
	hits, total, _ := s.QueryAccessEvents(ctx, c.ID, AccessFilter{Kind: "whitelist_miss", Port: 22, IP: "5.6.7.8"})
	if total != 1 || hits[0].Kind != "whitelist_miss" {
		t.Fatalf("filter: %+v %d", hits, total)
	}
	if _, total, _ = s.QueryAccessEvents(ctx, c.ID, AccessFilter{From: base.Add(30 * time.Second), Kind: "blacklist_drop"}); total != 0 {
		t.Fatalf("time filter: %d", total)
	}
	if page, total, _ := s.QueryAccessEvents(ctx, c.ID, AccessFilter{Limit: 1, Offset: 1}); total != 3 || len(page) != 1 {
		t.Fatalf("page: %+v total %d", page, total)
	}
}

func TestAccessOverflowResetsAndPurges(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:09", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	burst := 2 * time.Second
	if err := s.AddAccessEvents(ctx, c.ID, []AccessEvent{accessEv("1.2.3.4", base)}, 12, base, burst); err != nil {
		t.Fatal(err)
	}
	later := base.Add(time.Hour)
	if err := s.AddAccessEvents(ctx, c.ID, []AccessEvent{accessEv("1.2.3.4", later)}, 0, later, burst); err != nil {
		t.Fatal(err)
	}
	if dropped, _, _ := s.AccessOverflow(ctx, c.ID); dropped != 0 {
		t.Fatalf("overflow cleared: %d", dropped)
	}
	if n, err := s.PurgeAccessEvents(ctx, base.Add(time.Second)); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if _, total, _ := s.QueryAccessEvents(ctx, c.ID, AccessFilter{}); total != 1 {
		t.Fatalf("after purge: %d", total)
	}
	if err := s.AddAccessEvents(ctx, "agt_missing", nil, 1, base, burst); err != ErrNotFound {
		t.Fatalf("missing client: %v", err)
	}
}

func TestDeleteClientRemovesAccessEvents(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:03", Policy: []byte(`{}`)}
	s.CreateClient(ctx, c)
	now := time.Now().Truncate(time.Second)
	s.AddAccessEvents(ctx, c.ID, []AccessEvent{accessEv("1.2.3.4", now)}, 4, now, time.Second)
	if err := s.DeleteClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := s.QueryAccessEvents(ctx, c.ID, AccessFilter{}); total != 0 {
		t.Fatalf("events left: %d", total)
	}
	if dropped, _, _ := s.AccessOverflow(ctx, c.ID); dropped != 0 {
		t.Fatalf("overflow left: %d", dropped)
	}
}
