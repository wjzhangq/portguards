package hub

import (
	"context"
	"testing"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func TestTelemetryStoredWithoutReply(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.joinWith("10.0.0.8", func(h map[string]any) {
		h["gateway_macs"] = []string{"AA-BB-CC-DD-EE-01"}
		h["docker_nets"] = []string{"172.17.0.1/16", "nope"}
	})
	c, _ := e.st.ClientByMAC(ctx, hubtest.MAC("10.0.0.8"))
	topo, err := e.st.Topology(ctx, c.ID)
	if err != nil || len(topo.GatewayMACs) != 1 || topo.GatewayMACs[0] != "aa:bb:cc:dd:ee:01" ||
		len(topo.DockerNets) != 1 || topo.DockerNets[0] != "172.17.0.0/16" {
		t.Fatalf("hello topology: %+v %v", topo, err)
	}

	good := map[string]any{"port": 9000, "ip": "198.51.100.23", "mac": "AA-BB-CC-DD-EE-FF",
		"count": 12, "blacklisted": 0, "first_seen": "2026-12-09T08:00:10Z", "last_seen": "2026-12-09T08:00:55Z"}
	bad := map[string]any{"port": 1, "ip": "not-an-ip", "count": 1, "blacklisted": 0,
		"first_seen": "2026-12-09T08:00:10Z", "last_seen": "2026-12-09T08:00:55Z"}
	a.Send("samples_events", map[string]any{"dropped": 2, "events": []any{good, bad}})
	a.Send("samples_events", map[string]any{"dropped": 0, "events": []any{
		map[string]any{"port": 22, "ip": "::ffff:10.0.0.9", "count": 1, "blacklisted": 0,
			"first_seen": "2026-12-09T08:00:10Z", "last_seen": "2026-12-09T08:00:11Z"}}})
	a.Send("sessions_report", map[string]any{"ports": []any{
		map[string]any{"port": 9000, "tcp_established": 3, "udp": 1, "sources": 2},
		map[string]any{"port": 0, "tcp_established": 9, "udp": 0, "sources": 1},
	}})
	a.Send("egress_summary", map[string]any{"interval_secs": 60, "new_tcp": 4, "new_udp": 1, "established": 2,
		"by_dport": []any{map[string]any{"dport": 443, "new_tcp": 4, "new_udp": 0, "established": 2}}})
	a.Send("sampling_health", map[string]any{"available": true, "nflog_group": 3, "access_rate": 5,
		"access_events_enabled": true, "overruns": 1})
	a.Send("sessions_report", "nope")
	waitStored(t, a)

	evs, total, _ := e.st.QuerySampleEvents(ctx, c.ID, store.SampleFilter{})
	if total != 2 || evs[0].MAC != "aa:bb:cc:dd:ee:ff" || evs[1].IP != "10.0.0.9" {
		t.Fatalf("samples: %+v", evs)
	}
	if dropped, _, _ := e.st.SampleOverflow(ctx, c.ID); dropped != 2 {
		t.Fatalf("sample overflow: %d", dropped)
	}
	ports, _ := e.st.SessionPorts(ctx, c.ID)
	if len(ports) != 1 || ports[0].Port != 9000 || ports[0].TCPEstablished != 3 || ports[0].UDP != 1 {
		t.Fatalf("sessions: %+v", ports)
	}
	sum, ok, _ := e.st.EgressSummary(ctx, c.ID)
	if !ok || sum.NewTCP != 4 || len(sum.ByDPort) != 1 {
		t.Fatalf("summary: %+v %v", sum, ok)
	}
	health, ok, _ := e.st.SamplingHealth(ctx, c.ID)
	if !ok || !health.Available || health.NflogGroup == nil || *health.NflogGroup != 3 || health.Overruns != 1 {
		t.Fatalf("health: %+v %v", health, ok)
	}

	// an omitted hello side must not wipe a value stored earlier
	again := e.dial()
	again.Send("hello", hello("10.0.0.8", "m-10.0.0.8", 41, 125))
	mustMsg(t)(again.Expect("welcome", wait))
	topo, _ = e.st.Topology(ctx, c.ID)
	if len(topo.GatewayMACs) != 1 || topo.GatewayMACs[0] != "aa:bb:cc:dd:ee:01" || topo.DockerNets[0] != "172.17.0.0/16" {
		t.Fatalf("hello without topology wiped it: %+v", topo)
	}
}
