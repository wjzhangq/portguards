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

func TestEgressFeedGroupsLongConns(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", map[string]any{"egress_events": true})
	a.Send("egress_events", map[string]any{"dropped": 4, "events": []any{
		map[string]any{"seq": 41, "kind": "ssh_brute_force", "dst": "203.0.113.5", "dport": 22,
			"count": 5, "ts": "2026-12-09T07:59:58Z"},
		map[string]any{"seq": 42, "kind": "long_conn", "dst": "198.51.100.10", "dport": 443,
			"duration": 3630, "ts": "2026-12-09T08:00:10Z"},
		map[string]any{"seq": 43, "kind": "long_conn", "dst": "198.51.100.10", "dport": 443,
			"duration": 100, "ts": "2026-12-09T08:10:10Z"},
	}})
	b, id2 := e.agent("10.0.0.6", "m2", map[string]any{"egress_events": true})
	b.Send("egress_events", map[string]any{"dropped": 0, "events": []any{
		map[string]any{"seq": 1, "kind": "long_conn", "dst": "198.51.100.10", "dport": 443,
			"duration": 50, "ts": "2026-12-09T08:20:10Z"},
	}})
	a.Send("ssh_events", map[string]any{"events": []any{}})
	b.Send("ssh_events", map[string]any{"events": []any{}})
	expect(t, a, "ssh_ack")
	expect(t, b, "ssh_ack")

	var grouped struct {
		Total   int `json:"total"`
		Dropped int `json:"dropped"`
		Groups  []struct {
			ClientID string `json:"client_id"`
			Hostname string `json:"hostname"`
			Dst      string `json:"dst"`
			DPort    int    `json:"dport"`
			Duration int64  `json:"duration"`
			Count    int64  `json:"count"`
		} `json:"groups"`
		Events []any `json:"events"`
	}
	path := "/api/web/clients/" + id + "/egress-events?kind=long_conn"
	if code, body := adm.do("GET", path, nil, &grouped); code != 200 || grouped.Total != 1 || grouped.Dropped != 4 ||
		len(grouped.Groups) != 1 || grouped.Groups[0].Duration != 3730 || grouped.Groups[0].Count != 2 || grouped.Events != nil {
		t.Fatalf("client groups: %d %s", code, body)
	}
	var feed struct {
		Total   int  `json:"total"`
		Dropped *int `json:"dropped"`
		Groups  []struct {
			ClientID string `json:"client_id"`
			Hostname string `json:"hostname"`
			Duration int64  `json:"duration"`
			Count    int64  `json:"count"`
		} `json:"groups"`
	}
	if code, body := adm.do("GET", "/api/web/egress-events?kind=long_conn", nil, &feed); code != 200 || feed.Total != 2 ||
		feed.Dropped != nil || feed.Groups[0].ClientID != id2 || feed.Groups[0].Duration != 50 ||
		feed.Groups[1].ClientID != id || feed.Groups[1].Duration != 3730 || feed.Groups[1].Hostname != "host-10.0.0.5" {
		t.Fatalf("feed groups: %d %s", code, body)
	}
	var ssh struct {
		Total  int `json:"total"`
		Events []struct {
			ClientID string `json:"client_id"`
			Hostname string `json:"hostname"`
			Kind     string `json:"kind"`
		} `json:"events"`
	}
	q := "/api/web/egress-events?kind=ssh_brute_force&client_id=" + id
	if code, body := adm.do("GET", q, nil, &ssh); code != 200 || ssh.Total != 1 || ssh.Events[0].Kind != "ssh_brute_force" ||
		ssh.Events[0].ClientID != id || ssh.Events[0].Hostname != "host-10.0.0.5" {
		t.Fatalf("feed ssh: %d %s", code, body)
	}
	if code, _ := e.login("bob").do("GET", "/api/web/egress-events", nil, nil); code != 403 {
		t.Fatalf("normal user: %d", code)
	}
}
