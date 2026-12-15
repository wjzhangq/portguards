package reports

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
)

func setup(t *testing.T) (*Handler, *store.Store, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c := &store.Client{ID: store.NewClientID(), ClientIP: "10.0.0.5", Capabilities: json.RawMessage(`{"sampling":true,"rule_hits":true}`),
		CreatedAt: time.Now()}
	if err := st.CreateClient(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return New(st, audit.New(st)), st, c.ID
}

func TestStatsReport(t *testing.T) {
	h, st, id := setup(t)
	now := time.Unix(1_700_000_000, 0)
	h.now = func() time.Time { return now }
	var hits []RuleHit
	h.OnRuleHits = func(cid string, rh []RuleHit) {
		if cid == id {
			hits = rh
		}
	}
	ctx := context.Background()
	h.Process(ctx, id, "stats_report", json.RawMessage(`{"boot_id":"b1","stats":[
		{"port":8080,"mode":"deny","allowed":10,"dropped":2,"blacklisted":0},
		{"port":9000,"mode":"monitor","allowed":5,"dropped":0,"blacklisted":1}],
		"rule_hits":[{"port":8080,"kind":"whitelist","target":{"mac":"AA:BB:CC:DD:EE:01"},"last_hit":"2026-12-09T08:00:41Z"}]}`))
	rows, err := st.QueryStats(ctx, id, 0, time.Time{}, time.Time{})
	if err != nil || len(rows) != 2 || rows[0].Port != 8080 || rows[0].Allowed != 10 || rows[1].Blacklisted != 1 ||
		!rows[0].TS.Equal(now) || rows[0].BootID != "b1" {
		t.Fatalf("%+v %v", rows, err)
	}
	if len(hits) != 1 || hits[0].Port != 8080 || hits[0].Target.MAC != "aa:bb:cc:dd:ee:01" || hits[0].LastHit.IsZero() {
		t.Fatalf("hits %+v", hits)
	}
	// malformed report is ignored without panicking
	h.Process(ctx, id, "stats_report", json.RawMessage(`{"stats":"x"}`))
}

func TestEvents(t *testing.T) {
	h, st, id := setup(t)
	ctx := context.Background()
	get := func() *store.Client {
		c, err := st.ClientByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	h.Process(ctx, id, "event", json.RawMessage(`{"event":"sampling_unavailable","reason":"nflog busy"}`))
	var caps map[string]any
	json.Unmarshal(get().Capabilities, &caps)
	if caps["sampling"] != false || caps["sampling_unavailable"] != "nflog busy" || caps["rule_hits"] != true {
		t.Fatalf("caps %v", caps)
	}
	h.Process(ctx, id, "event", json.RawMessage(`{"event":"sampling_available","nflog_group":3}`))
	caps = nil
	json.Unmarshal(get().Capabilities, &caps)
	if caps["sampling"] != true || caps["sampling_unavailable"] != nil {
		t.Fatalf("caps %v", caps)
	}

	h.Process(ctx, id, "event", json.RawMessage(`{"event":"apply_failed","error":"nft: busy"}`))
	if get().Alert != "nft: busy" {
		t.Fatalf("alert %q", get().Alert)
	}
	h.Process(ctx, id, "event", json.RawMessage(`{"event":"interfaces_changed","interfaces":[{"name":"eth0"}]}`))
	if string(get().Interfaces) != `[{"name":"eth0"}]` {
		t.Fatalf("ifs %s", get().Interfaces)
	}
	if r := h.Process(ctx, id, "event", json.RawMessage(`{"event":"shutdown","reason":"SIGTERM"}`)); r != "shutdown: SIGTERM" {
		t.Fatalf("reason %q", r)
	}
	if get().OfflineReason != "shutdown: SIGTERM" {
		t.Fatalf("offline %q", get().OfflineReason)
	}
	logs, _, _ := audit.New(st).Query(ctx, store.AuditFilter{ClientID: id, Limit: 10})
	if len(logs) < 2 {
		t.Fatalf("expected audited events, got %d", len(logs))
	}
}

func TestPurge(t *testing.T) {
	h, st, id := setup(t)
	ctx := context.Background()
	old := time.Now().Add(-40 * 24 * time.Hour)
	st.InsertStats(ctx, []store.StatRow{{ClientID: id, Port: 1, TS: old}, {ClientID: id, Port: 1, TS: time.Now()}})
	h.Purge(ctx, 30*24*time.Hour)
	rows, _ := st.QueryStats(ctx, id, 0, time.Time{}, time.Time{})
	if len(rows) != 1 {
		t.Fatalf("rows %d", len(rows))
	}
}

func TestPurgeAccess(t *testing.T) {
	h, st, id := setup(t)
	ctx := context.Background()
	old := time.Now().Add(-10 * 24 * time.Hour)
	ev := store.AccessEvent{Port: 80, Kind: "blacklist_drop", IP: "1.2.3.4", Samples: 1, SampleRate: 5,
		FirstSeen: old, LastSeen: old, ReceivedAt: old}
	if err := st.AddAccessEvents(ctx, id, []store.AccessEvent{ev}, 3, old, time.Second); err != nil {
		t.Fatal(err)
	}
	h.PurgeAccess(ctx, 7*24*time.Hour)
	if _, total, _ := st.QueryAccessEvents(ctx, id, store.AccessFilter{}); total != 0 {
		t.Fatalf("rows %d", total)
	}
	if dropped, _, _ := st.AccessOverflow(ctx, id); dropped != 0 {
		t.Fatalf("overflow %d", dropped)
	}
	sample := store.SampleEvent{Port: 80, IP: "1.2.3.4", Count: 1, FirstSeen: old, LastSeen: old, ReceivedAt: old}
	if err := st.AddSampleEvents(ctx, id, []store.SampleEvent{sample}, 2, old, time.Second); err != nil {
		t.Fatal(err)
	}
	h.PurgeAccess(ctx, 7*24*time.Hour)
	if _, total, _ := st.QuerySampleEvents(ctx, id, store.SampleFilter{}); total != 0 {
		t.Fatalf("sample rows %d", total)
	}
	if dropped, _, _ := st.SampleOverflow(ctx, id); dropped != 0 {
		t.Fatalf("sample overflow %d", dropped)
	}
}

func TestTopologyEvent(t *testing.T) {
	h, st, id := setup(t)
	ctx := context.Background()
	before, _, _ := audit.New(st).Query(ctx, store.AuditFilter{ClientID: id, Limit: 10})
	h.Process(ctx, id, "event", json.RawMessage(`{"event":"topology_changed","gateway_macs":["AA:BB:CC:DD:EE:01"],"docker_nets":["172.17.0.1/16"]}`))
	h.Process(ctx, id, "event", json.RawMessage(`{"event":"topology_changed","docker_nets":["10.1.0.0/16"]}`))
	topo, err := st.Topology(ctx, id)
	if err != nil || len(topo.GatewayMACs) != 1 || topo.GatewayMACs[0] != "aa:bb:cc:dd:ee:01" ||
		len(topo.DockerNets) != 1 || topo.DockerNets[0] != "10.1.0.0/16" {
		t.Fatalf("topology: %+v %v", topo, err)
	}
	after, _, _ := audit.New(st).Query(ctx, store.AuditFilter{ClientID: id, Limit: 10})
	if len(after) != len(before) {
		t.Fatalf("topology was audited: before %d after %d", len(before), len(after))
	}
}

func TestPurgeEgress(t *testing.T) {
	h, st, id := setup(t)
	ctx := context.Background()
	old := time.Now().Add(-10 * 24 * time.Hour)
	ev := store.EgressEvent{Seq: 1, Kind: "long_conn", Dst: "198.51.100.10", DPort: 443, Duration: 3600, At: old, ReceivedAt: old}
	if err := st.AddEgressEvents(ctx, id, []store.EgressEvent{ev}, 3, old, time.Second); err != nil {
		t.Fatal(err)
	}
	h.PurgeEgress(ctx, 7*24*time.Hour)
	if _, total, _ := st.QueryEgressEvents(ctx, id, store.EgressFilter{}); total != 0 {
		t.Fatalf("rows %d", total)
	}
	if dropped, _, _ := st.EgressOverflow(ctx, id); dropped != 0 {
		t.Fatalf("overflow %d", dropped)
	}
}
