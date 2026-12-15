package store

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSampleEvents(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:10", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1700000000, 0)
	burst := 2 * time.Second
	first := SampleEvent{Port: 80, IP: "1.2.3.4", MAC: "aa:bb:cc:dd:ee:ff", Count: 4, Blacklisted: 1,
		FirstSeen: base, LastSeen: base, ReceivedAt: base}
	later := SampleEvent{Port: 22, IP: "5.6.7.8", Count: 9, FirstSeen: base.Add(time.Minute), LastSeen: base.Add(time.Minute), ReceivedAt: base}
	if err := s.AddSampleEvents(ctx, c.ID, []SampleEvent{first, later}, 3, base, burst); err != nil {
		t.Fatal(err)
	}
	cont := SampleEvent{Port: 80, IP: "9.9.9.9", Count: 1, FirstSeen: base, LastSeen: base.Add(time.Second), ReceivedAt: base}
	if err := s.AddSampleEvents(ctx, c.ID, []SampleEvent{cont}, 0, base.Add(time.Second), burst); err != nil {
		t.Fatal(err)
	}
	dropped, at, err := s.SampleOverflow(ctx, c.ID)
	if err != nil || dropped != 3 || !at.Equal(base) {
		t.Fatalf("overflow during burst: %d %v %v", dropped, at, err)
	}
	all, total, err := s.QuerySampleEvents(ctx, c.ID, SampleFilter{})
	if err != nil || total != 3 || all[0].IP != "5.6.7.8" || all[0].MAC != "" {
		t.Fatalf("query: %+v %d %v", all, total, err)
	}
	hits, total, _ := s.QuerySampleEvents(ctx, c.ID, SampleFilter{Port: 80, IP: "1.2.3.4"})
	if total != 1 || hits[0].Blacklisted != 1 {
		t.Fatalf("filter: %+v %d", hits, total)
	}
	next := base.Add(time.Hour)
	kept := first
	kept.ReceivedAt, kept.LastSeen = next, next
	if err := s.AddSampleEvents(ctx, c.ID, []SampleEvent{kept}, 0, next, burst); err != nil {
		t.Fatal(err)
	}
	if dropped, _, _ = s.SampleOverflow(ctx, c.ID); dropped != 0 {
		t.Fatalf("overflow cleared: %d", dropped)
	}
	if n, err := s.PurgeSampleEvents(ctx, base.Add(time.Second)); err != nil || n != 3 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if err := s.AddSampleEvents(ctx, "agt_missing", nil, 1, base, burst); err != ErrNotFound {
		t.Fatalf("missing client: %v", err)
	}
}

func TestSessionsEgressHealthAndTopology(t *testing.T) {
	s := openTest(t)
	c := &Client{MAC: "00:16:3e:01:02:11", Policy: []byte(`{}`)}
	if err := s.CreateClient(ctx, c); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1700000100, 0)
	rows := []SessionPort{{Port: 22, TCPEstablished: 3, UDP: 0, Sources: 2}, {Port: 53, TCPEstablished: 0, UDP: 5, Sources: 4}}
	if err := s.ReplaceSessions(ctx, c.ID, rows, at); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceSessions(ctx, c.ID, []SessionPort{{Port: 22, TCPEstablished: 1, Sources: 1}}, at); err != nil {
		t.Fatal(err)
	}
	got, err := s.SessionPorts(ctx, c.ID)
	if err != nil || len(got) != 1 || got[0].TCPEstablished != 1 || got[0].UDP != 0 {
		t.Fatalf("sessions: %+v %v", got, err)
	}
	if err := s.ReplaceSessions(ctx, c.ID, nil, at); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.SessionPorts(ctx, c.ID); len(got) != 0 {
		t.Fatalf("cleared: %+v", got)
	}

	group := 3
	sum := EgressSummary{IntervalSecs: 60, NewTCP: 4, NewUDP: 1, Established: 2,
		ByDPort: []EgressDport{{DPort: 443, NewTCP: 4, Established: 2}}, ReportedAt: at}
	if err := s.SaveEgressSummary(ctx, c.ID, sum); err != nil {
		t.Fatal(err)
	}
	health := SamplingHealth{Available: true, NflogGroup: &group, AccessRate: 5, AccessEventsEnabled: true, Overruns: 2, ReportedAt: at}
	if err := s.SaveSamplingHealth(ctx, c.ID, health); err != nil {
		t.Fatal(err)
	}
	loaded, ok, err := s.EgressSummary(ctx, c.ID)
	if err != nil || !ok || loaded.NewTCP != 4 || len(loaded.ByDPort) != 1 || loaded.ByDPort[0].DPort != 443 {
		t.Fatalf("summary: %+v %v %v", loaded, ok, err)
	}
	h, ok, err := s.SamplingHealth(ctx, c.ID)
	if err != nil || !ok || !h.Available || h.NflogGroup == nil || *h.NflogGroup != 3 || h.Overruns != 2 {
		t.Fatalf("health: %+v %v %v", h, ok, err)
	}
	health.NflogGroup = nil
	health.Available = false
	if err := s.SaveSamplingHealth(ctx, c.ID, health); err != nil {
		t.Fatal(err)
	}
	if h, _, _ = s.SamplingHealth(ctx, c.ID); h.Available || h.NflogGroup != nil {
		t.Fatalf("health cleared group: %+v", h)
	}

	macs := json.RawMessage(`["AA-BB-CC-DD-EE-FF","zz","aa:bb:cc:dd:ee:ff"]`)
	nets := json.RawMessage(`["172.17.0.1/16","nope","2001:db8::/32"]`)
	if err := s.ApplyTopology(ctx, c.ID, macs, nets, at); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyTopology(ctx, c.ID, nil, json.RawMessage(`["10.1.0.0/16"]`), at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	topo, err := s.Topology(ctx, c.ID)
	if err != nil || len(topo.GatewayMACs) != 1 || topo.GatewayMACs[0] != "aa:bb:cc:dd:ee:ff" ||
		len(topo.DockerNets) != 1 || topo.DockerNets[0] != "10.1.0.0/16" {
		t.Fatalf("topology: %+v %v", topo, err)
	}
	if err := s.DeleteClient(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := s.QuerySampleEvents(ctx, c.ID, SampleFilter{}); total != 0 {
		t.Fatalf("samples after delete: %d", total)
	}
	if _, ok, _ = s.EgressSummary(ctx, c.ID); ok {
		t.Fatal("summary survived delete")
	}
	if topo, _ = s.Topology(ctx, c.ID); len(topo.GatewayMACs) != 0 {
		t.Fatalf("topology survived delete: %+v", topo)
	}
}
