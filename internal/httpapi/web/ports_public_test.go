package web

import (
	"testing"

	"github.com/wjzhangq/portguards/internal/policy"
)

func TestServerPortRowsPublicCounts(t *testing.T) {
	p := policy.Empty()
	p.Ports = []policy.Port{{Port: 80, Mode: policy.Allow}, {Port: 443, Mode: policy.Deny}}
	p.PublicWhitelist = []policy.Rule{{Target: policy.Target{IP: "10.0.0.1"}}}
	p.PublicBlacklist = []policy.Rule{{Target: policy.Target{IP: "1.1.1.1"}}, {Target: policy.Target{IP: "1.0.0.1"}}}
	rows := ServerPortRows(p, nil)
	if len(rows) != 2 || rows[0].PublicWhitelist != 1 || rows[0].PublicBlacklist != 2 || rows[1].PublicBlacklist != 2 {
		t.Fatalf("%+v", rows)
	}
}

func TestApplyExec(t *testing.T) {
	rows := []PortRow{{Port: 80}, {Port: 443}}
	applyExec(rows, []policy.PortExec{
		{Port: 80, Status: policy.ExecApplied},
		{Port: 443, Status: policy.ExecDiverged, Detail: "mode is allow, server has deny"},
	})
	if rows[0].Exec != "applied" || rows[0].ExecDetail != "" || rows[1].Exec != "diverged" || rows[1].ExecDetail == "" {
		t.Fatalf("%+v", rows)
	}
}

func TestHasPublicLists(t *testing.T) {
	if hasPublicLists(nil) || hasPublicLists([]byte(`{"mode":"deny","whitelist":[]}`)) {
		t.Fatal("missing keys must not count as reported")
	}
	if !hasPublicLists([]byte(`{"public_whitelist":[]}`)) || !hasPublicLists([]byte(`{"public_blacklist":null}`)) {
		t.Fatal("either key means the client reported host lists")
	}
}
