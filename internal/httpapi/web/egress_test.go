package web

import "testing"

func TestEgressEventsEndpoint(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", map[string]any{"egress_events": true})
	a.Send("egress_events", map[string]any{"dropped": 4, "events": []any{
		map[string]any{"seq": 41, "kind": "ssh_brute_force", "dst": "203.0.113.5", "dport": 22,
			"count": 5, "ts": "2026-12-09T07:59:58Z"},
		map[string]any{"seq": 42, "kind": "long_conn", "dst": "198.51.100.10", "dport": 443,
			"duration": 3630, "ts": "2026-12-09T08:00:10Z"},
		map[string]any{"seq": 43, "kind": "scan", "dst": "203.0.113.5", "dport": 22,
			"count": 5, "ts": "2026-12-09T07:59:58Z"},
	}})
	a.Send("ssh_events", map[string]any{"events": []any{}})
	expect(t, a, "ssh_ack")

	var resp struct {
		Total   int              `json:"total"`
		Dropped int              `json:"dropped"`
		At      string           `json:"dropped_at"`
		Events  []map[string]any `json:"events"`
	}
	path := "/api/web/clients/" + id + "/egress-events"
	if code, b := adm.do("GET", path, nil, &resp); code != 200 || resp.Total != 2 || resp.Dropped != 4 || resp.At == "" ||
		resp.Events[0]["dst"] != "198.51.100.10" || resp.Events[1]["kind"] != "ssh_brute_force" {
		t.Fatalf("all: %d %s", code, b)
	}
	adm.do("GET", path+"?kind=ssh_brute_force&dst=203.0.113.5", nil, &resp)
	if resp.Total != 1 || resp.Events[0]["count"] != float64(5) || resp.Events[0]["dport"] != float64(22) {
		t.Fatalf("filtered: %+v", resp)
	}
	if code, _ := adm.do("GET", path+"?kind=scan", nil, nil); code != 400 {
		t.Fatalf("bad kind: %d", code)
	}
	if code, _ := adm.do("GET", path+"?dst=2001:db8::1", nil, nil); code != 400 {
		t.Fatalf("bad dst: %d", code)
	}
	if code, _ := adm.do("GET", path+"?from=yesterday", nil, nil); code != 400 {
		t.Fatalf("bad from: %d", code)
	}
	if code, _ := e.login("bob").do("GET", path, nil, nil); code != 403 {
		t.Fatalf("normal user: %d", code)
	}
}
