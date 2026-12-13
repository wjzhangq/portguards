package hub

import (
	"bytes"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/policy"
)

func TestSnapshotPrefersNewerCheck(t *testing.T) {
	c := &Conn{}
	c.notePortsReport([]byte(`{"revision":1,"ports":[{"port":22}]}`))
	c.noteChecked(2, []policy.ObservedPort{{Port: 80, Mode: policy.Allow, Configured: true}})
	obs := policy.ParseObservation(c.bestSnapshot())
	if obs == nil || obs.Revision != 2 || len(obs.Ports) != 1 || obs.Ports[0].Port != 80 {
		t.Fatalf("newer list wins: %s", c.bestSnapshot())
	}
	c.notePortsReport([]byte(`{"revision":2,"ports":[{"port":80,"tcp":true}]}`))
	if !bytes.Contains(c.bestSnapshot(), []byte(`"tcp"`)) {
		t.Fatalf("same revision keeps the report: %s", c.bestSnapshot())
	}
	c.notePortsReport([]byte(`{"revision":1,"ports":[{"port":1}]}`))
	if bytes.Contains(c.bestSnapshot(), []byte(`"port":1`)) {
		t.Fatalf("stale report must not replace: %s", c.bestSnapshot())
	}
}

func TestCheckedKeepsListenTimes(t *testing.T) {
	since := time.Date(2026, 12, 13, 1, 2, 3, 0, time.UTC)
	seen := since.Add(time.Minute)
	c := &Conn{}
	c.noteChecked(4, []policy.ObservedPort{{Port: 80, ListenSince: &since, ClosedAt: &seen, LastAccess: &seen}})
	raw := c.bestSnapshot()
	for _, key := range []string{`"listen_since"`, `"closed_at"`, `"last_access"`} {
		if !bytes.Contains(raw, []byte(key)) {
			t.Fatalf("list snapshot dropped %s: %s", key, raw)
		}
	}
}
