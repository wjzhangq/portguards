package hub

import (
	"context"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func egressAlert(seq int64, kind, dst string, port int, count, duration int64) map[string]any {
	return map[string]any{"seq": seq, "kind": kind, "dst": dst, "dport": port,
		"count": count, "duration": duration, "ts": "2026-12-09T07:59:58Z"}
}

func TestEgressEventsStoredWithoutReply(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.join("10.0.0.5", "m1")
	c, _ := e.st.ClientByMAC(ctx, hubtest.MAC("10.0.0.5"))
	good := egressAlert(41, "ssh_brute_force", "::ffff:203.0.113.5", 22, 5, 0)
	bad := egressAlert(42, "long_conn", "not-an-ip", 443, 0, 3600)
	a.Send("egress_events", map[string]any{"dropped": 2, "events": []any{good, bad}})
	// the next chunk of the same report carries dropped 0
	a.Send("egress_events", map[string]any{"dropped": 0, "events": []any{
		egressAlert(43, "long_conn", "198.51.100.10", 443, 9, 3630)}})
	waitStored(t, a)
	evs, total, _ := e.st.QueryEgressEvents(ctx, c.ID, store.EgressFilter{})
	if total != 2 || evs[0].Kind != "long_conn" || evs[0].Dst != "198.51.100.10" || evs[0].Duration != 3630 || evs[0].Count != 0 {
		t.Fatalf("stored: %+v", evs)
	}
	if evs[1].Kind != "ssh_brute_force" || evs[1].Dst != "203.0.113.5" || evs[1].Count != 5 || evs[1].DPort != 22 {
		t.Fatalf("brute: %+v", evs[1])
	}
	dropped, _, _ := e.st.EgressOverflow(ctx, c.ID)
	if dropped != 2 {
		t.Fatalf("overflow cleared by continuation: %d", dropped)
	}
	many := make([]any, maxEgressBatch+1)
	for i := range many {
		many[i] = egressAlert(int64(i+1), "ssh_brute_force", "203.0.113.5", 22, 5, 0)
	}
	a.Send("egress_events", map[string]any{"dropped": 1, "events": many})
	a.Send("egress_events", "nope")
	waitStored(t, a)
	if _, total, _ = e.st.QueryEgressEvents(ctx, c.ID, store.EgressFilter{}); total != 2 {
		t.Fatalf("oversized stored: %d", total)
	}
	if dropped, _, _ = e.st.EgressOverflow(ctx, c.ID); dropped != 2 {
		t.Fatalf("overflow changed by a rejected batch: %d", dropped)
	}
}

func TestEgressEventValidation(t *testing.T) {
	now := time.Now()
	ok := EgressEvent{Seq: 41, Kind: "ssh_brute_force", Dst: "::ffff:203.0.113.5", DPort: 22, Count: 5, TS: "2026-12-09T07:59:58Z"}
	se, valid := toEgressEvent(ok, now)
	if !valid || se.Dst != "203.0.113.5" || se.Count != 5 || se.Duration != 0 {
		t.Fatalf("valid brute: %+v %v", se, valid)
	}
	long := EgressEvent{Seq: 42, Kind: "long_conn", Dst: "198.51.100.10", DPort: 443, Count: 9, Duration: 3630, TS: ok.TS}
	if se, valid = toEgressEvent(long, now); !valid || se.Duration != 3630 || se.Count != 0 || se.DPort != 443 {
		t.Fatalf("valid long: %+v %v", se, valid)
	}
	cases := map[string]func(*EgressEvent){
		"seq":      func(e *EgressEvent) { e.Seq = 0 },
		"kind":     func(e *EgressEvent) { e.Kind = "scan" },
		"dst":      func(e *EgressEvent) { e.Dst = "2001:db8::1" },
		"port":     func(e *EgressEvent) { e.DPort = 0 },
		"highport": func(e *EgressEvent) { e.DPort = 70000 },
		"sshport":  func(e *EgressEvent) { e.DPort = 2222 },
		"count":    func(e *EgressEvent) { e.Count = 0 },
		"ts":       func(e *EgressEvent) { e.TS = "yesterday" },
	}
	for name, mod := range cases {
		ev := ok
		mod(&ev)
		if _, valid := toEgressEvent(ev, now); valid {
			t.Errorf("%s: should be invalid", name)
		}
	}
	long.Duration = 0
	if _, valid = toEgressEvent(long, now); valid {
		t.Fatal("long connection without duration should be invalid")
	}
}
