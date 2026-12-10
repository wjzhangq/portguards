package hub

import (
	"encoding/json"
	"testing"
	"time"
)

// waitProcs polls LiveState until cond holds or the wait expires.
func waitProcs(t *testing.T, e *env, id string, cond func(json.RawMessage) bool) json.RawMessage {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if l := e.hub.LiveState(id); l != nil && cond(l.Procs) {
			return l.Procs
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("procs state not reached")
	return nil
}

func procsCount(raw json.RawMessage) int {
	var r ProcsReport
	if json.Unmarshal(raw, &r) != nil {
		return -1
	}
	return len(r.Procs)
}

func TestProcsReportStoredAndValidated(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	if l := e.hub.LiveState(id); l == nil || l.Procs != nil {
		t.Fatalf("procs before any report: %+v", l)
	}

	good := map[string]any{"procs": []map[string]any{
		{"port": 22, "proto": "tcp", "pid": 812, "ppid": 1, "name": "sshd", "cmdline": "/usr/sbin/sshd -D", "container": nil, "via_proxy": false},
	}, "truncated": false}
	a.Send("procs_report", good)
	waitProcs(t, e, id, func(r json.RawMessage) bool { return procsCount(r) == 1 })

	// oversize report is dropped
	big := make([]map[string]any, 1025)
	for i := range big {
		big[i] = map[string]any{"port": 1000 + i, "proto": "tcp", "pid": i + 2, "ppid": 1, "name": "x", "cmdline": "x", "container": nil, "via_proxy": false}
	}
	a.Send("procs_report", map[string]any{"procs": big, "truncated": true})
	// malformed reports are dropped
	a.Send("procs_report", map[string]any{"procs": "nope"})
	a.Send("procs_report", map[string]any{"truncated": false})
	// a later valid report proves the bad ones were processed and ignored
	two := map[string]any{"procs": []map[string]any{
		{"port": 22, "proto": "tcp", "pid": 812, "ppid": 1, "name": "sshd", "cmdline": "sshd", "container": nil, "via_proxy": false},
		{"port": 80, "proto": "tcp", "pid": 900, "ppid": 1, "name": "nginx", "cmdline": "nginx", "container": "web", "via_proxy": false},
	}, "truncated": false}
	a.Send("procs_report", two)
	raw := waitProcs(t, e, id, func(r json.RawMessage) bool { return procsCount(r) != 1 })
	if n := procsCount(raw); n != 2 {
		t.Fatalf("procs count %d, want 2 (bad reports must be dropped)", n)
	}
}
