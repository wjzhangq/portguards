package hub

import (
	"context"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func accessEvent(port int, kind, ip string) map[string]any {
	return map[string]any{"port": port, "kind": kind, "ip": ip, "samples": 5, "sample_rate": 5,
		"first_seen": "2026-12-09T07:59:10Z", "last_seen": "2026-12-09T07:59:55Z"}
}

// waitStored sends an ssh_events barrier. The worker is serial, so the ack
// means every access_events message sent before it has been stored.
func waitStored(t *testing.T, a *hubtest.Agent) {
	t.Helper()
	a.Send("ssh_events", map[string]any{"events": []any{}})
	mustMsg(t)(a.Expect("ssh_ack", wait))
}

func TestAccessEventsStoredWithoutReply(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.join("10.0.0.5", "m1")
	c, _ := e.st.ClientByMAC(ctx, hubtest.MAC("10.0.0.5"))
	good := accessEvent(80, "blacklist_drop", "1.2.3.4")
	good["mac"] = "AA-BB-CC-DD-EE-FF"
	bad := accessEvent(22, "whitelist_miss", "not-an-ip")
	a.Send("access_events", map[string]any{"dropped": 12, "events": []any{good, bad}})
	// the next chunk of the same report carries dropped 0
	a.Send("access_events", map[string]any{"dropped": 0, "events": []any{
		accessEvent(22, "whitelist_accept", "::ffff:10.0.0.9")}})
	waitStored(t, a)
	evs, total, _ := e.st.QueryAccessEvents(ctx, c.ID, store.AccessFilter{})
	if total != 2 || evs[0].Kind != "whitelist_accept" || evs[0].IP != "10.0.0.9" || evs[1].MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("stored: %+v", evs)
	}
	dropped, _, _ := e.st.AccessOverflow(ctx, c.ID)
	if dropped != 12 {
		t.Fatalf("overflow cleared by continuation: %d", dropped)
	}
	// an oversized batch is discarded and does not answer
	many := make([]any, maxAccessBatch+1)
	for i := range many {
		many[i] = accessEvent(80, "blacklist_drop", "1.2.3.4")
	}
	a.Send("access_events", map[string]any{"dropped": 1, "events": many})
	a.Send("access_events", "nope")
	waitStored(t, a)
	if _, total, _ = e.st.QueryAccessEvents(ctx, c.ID, store.AccessFilter{}); total != 2 {
		t.Fatalf("oversized stored: %d", total)
	}
	if dropped, _, _ = e.st.AccessOverflow(ctx, c.ID); dropped != 12 {
		t.Fatalf("overflow changed by a rejected batch: %d", dropped)
	}
}

func TestAccessBurst(t *testing.T) {
	if accessBurst(60) != 5*time.Second || accessBurst(1) != 500*time.Millisecond || accessBurst(0) != 200*time.Millisecond {
		t.Fatalf("burst: 60=%s 1=%s 0=%s", accessBurst(60), accessBurst(1), accessBurst(0))
	}
}

func TestAccessEventValidation(t *testing.T) {
	now := time.Now()
	ok := AccessEvent{Port: 80, Kind: "blacklist_drop", IP: "::ffff:1.2.3.4", MAC: "aa-bb-cc-dd-ee-ff",
		Samples: 1, SampleRate: 5, FirstSeen: "2026-12-09T07:59:10Z", LastSeen: "2026-12-09T07:59:55Z"}
	se, valid := toAccessEvent(ok, now)
	if !valid || se.IP != "1.2.3.4" || se.MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("valid event: %+v %v", se, valid)
	}
	cases := map[string]func(*AccessEvent){
		"port":     func(e *AccessEvent) { e.Port = 0 },
		"kind":     func(e *AccessEvent) { e.Kind = "sample" },
		"ip":       func(e *AccessEvent) { e.IP = "2001:db8::1" },
		"mac":      func(e *AccessEvent) { e.MAC = "not-a-mac" },
		"samples":  func(e *AccessEvent) { e.Samples = 0 },
		"rate":     func(e *AccessEvent) { e.SampleRate = 0 },
		"first":    func(e *AccessEvent) { e.FirstSeen = "yesterday" },
		"order":    func(e *AccessEvent) { e.FirstSeen, e.LastSeen = e.LastSeen, e.FirstSeen },
		"highport": func(e *AccessEvent) { e.Port = 70000 },
	}
	for name, mod := range cases {
		ev := ok
		mod(&ev)
		if _, valid := toAccessEvent(ev, now); valid {
			t.Errorf("%s: should be invalid", name)
		}
	}
	ok.MAC = ""
	if se, valid = toAccessEvent(ok, now); !valid || se.MAC != "" {
		t.Fatalf("optional mac: %+v %v", se, valid)
	}
}
