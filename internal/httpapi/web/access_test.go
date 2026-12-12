package web

import "testing"

func TestAccessEventsEndpoint(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", map[string]any{"access_events": true})
	a.Send("access_events", map[string]any{"dropped": 4, "events": []any{
		map[string]any{"port": 80, "kind": "blacklist_drop", "ip": "1.2.3.4", "mac": "aa:bb:cc:dd:ee:ff",
			"samples": 5, "sample_rate": 5, "first_seen": "2026-12-09T07:59:10Z", "last_seen": "2026-12-09T07:59:55Z"},
		map[string]any{"port": 22, "kind": "whitelist_miss", "ip": "5.6.7.8",
			"samples": 9, "sample_rate": 5, "first_seen": "2026-12-09T07:59:20Z", "last_seen": "2026-12-09T08:00:40Z"},
		map[string]any{"port": 1, "kind": "nope", "ip": "1.2.3.4", "samples": 1, "sample_rate": 1,
			"first_seen": "2026-12-09T07:59:10Z", "last_seen": "2026-12-09T07:59:55Z"},
	}})
	a.Send("ssh_events", map[string]any{"events": []any{}})
	expect(t, a, "ssh_ack")

	var resp struct {
		Total   int              `json:"total"`
		Dropped int              `json:"dropped"`
		At      string           `json:"dropped_at"`
		Events  []map[string]any `json:"events"`
	}
	path := "/api/web/clients/" + id + "/access-events"
	if code, b := adm.do("GET", path, nil, &resp); code != 200 || resp.Total != 2 || resp.Dropped != 4 || resp.At == "" ||
		resp.Events[0]["ip"] != "5.6.7.8" || resp.Events[1]["mac"] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("all: %d %s", code, b)
	}
	adm.do("GET", path+"?kind=blacklist_drop&port=80", nil, &resp)
	if resp.Total != 1 || resp.Events[0]["samples"] != float64(5) {
		t.Fatalf("filtered: %+v", resp)
	}
	if code, _ := adm.do("GET", path+"?kind=sample", nil, nil); code != 400 {
		t.Fatalf("bad kind: %d", code)
	}
	if code, _ := adm.do("GET", path+"?ip=2001:db8::1", nil, nil); code != 400 {
		t.Fatalf("bad ip: %d", code)
	}
	if code, _ := adm.do("GET", path+"?port=70000", nil, nil); code != 400 {
		t.Fatalf("bad port: %d", code)
	}
	if code, _ := adm.do("GET", path+"?from=yesterday", nil, nil); code != 400 {
		t.Fatalf("bad from: %d", code)
	}
	if code, _ := e.login("bob").do("GET", path, nil, nil); code != 403 {
		t.Fatalf("normal user: %d", code)
	}
}
