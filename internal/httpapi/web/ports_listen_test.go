package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func TestPortsSortedByLastAccess(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.9", "m-sort", nil)
	path := "/api/web/clients/" + id + "/ports"
	a.Send("ports_report", map[string]any{"revision": 1, "ports": []any{
		map[string]any{"port": 22, "tcp": true, "open": true, "mode": "allow", "last_access": "2026-12-13T01:00:00Z"},
		map[string]any{"port": 80, "tcp": true, "open": true, "mode": "allow"},
		map[string]any{"port": 9000, "tcp": true, "open": false, "mode": "deny", "last_access": "2026-12-13T02:00:00Z"},
	}})
	ports := waitPorts(t, adm, path, func(p map[string]any) bool {
		return portField(p, 9000, "last_access") != nil && portField(p, 22, "last_access") != nil
	})
	got := portNumbers(ports)
	want := []float64{9000, 22, 80}
	if len(got) != len(want) {
		t.Fatalf("order %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}
}

func TestStampKeepsLaterAccess(t *testing.T) {
	live := time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)
	row := map[string]json.RawMessage{
		"port": rawNum(80), "open": json.RawMessage("true"), "last_access": rawTime(live),
	}
	stampLiveRow(row, store.PortListen{LastAccess: live.Add(-time.Hour)}, true, nil)
	if !stampedTime(t, row["last_access"]).Equal(live) {
		t.Fatalf("stored access beat snapshot: %s", row["last_access"])
	}
	newer := live.Add(time.Hour)
	stampLiveRow(row, store.PortListen{}, false, map[int]time.Time{80: newer})
	if !stampedTime(t, row["last_access"]).Equal(newer) {
		t.Fatalf("sample did not win: %s", row["last_access"])
	}
	blank := map[string]json.RawMessage{"port": rawNum(81), "last_access": json.RawMessage("null")}
	stampLiveRow(blank, store.PortListen{}, false, nil)
	if string(blank["last_access"]) != "null" {
		t.Fatalf("invented access: %s", blank["last_access"])
	}
}

func stampedTime(t *testing.T, raw json.RawMessage) time.Time {
	t.Helper()
	var got time.Time
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestLaterSampleBeatsStoredAccess(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.8", "m-listen", nil)
	path := "/api/web/clients/" + id + "/ports"
	stored := "2026-12-13T01:03:03Z"
	a.Send("ports_report", map[string]any{"revision": 1, "ports": []any{
		map[string]any{"port": 80, "tcp": true, "open": true, "mode": "monitor", "last_access": stored},
	}})
	waitPorts(t, adm, path, func(p map[string]any) bool {
		return timeEqual(portField(p, 80, "last_access"), stored)
	})
	later := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	ev := store.AccessEvent{Port: 80, Kind: "blacklist_drop", IP: "1.2.3.4", Samples: 1, SampleRate: 5,
		FirstSeen: later, LastSeen: later, ReceivedAt: later}
	if err := e.deps.Store.AddAccessEvents(t.Context(), id, []store.AccessEvent{ev}, 0, later, 0); err != nil {
		t.Fatal(err)
	}
	waitPorts(t, adm, path, func(p map[string]any) bool {
		return timeEqual(portField(p, 80, "last_access"), later.Format(time.RFC3339))
	})
}

func TestPortListenReportAndDelete(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.8", "m-listen", nil)
	path := "/api/web/clients/" + id + "/ports"
	since := "2026-12-13T01:02:03Z"
	accessAt := "2026-12-13T01:03:03Z"
	a.Send("ports_report", map[string]any{"revision": 1, "ports": []any{
		map[string]any{"port": 80, "tcp": true, "open": true, "mode": "allow", "listen_since": since, "last_access": accessAt},
		map[string]any{"port": 22, "tcp": true, "open": false, "mode": "allow", "protected": true},
		map[string]any{"port": 9000, "open": false, "mode": "monitor", "configured": true},
	}})
	ports := waitPorts(t, adm, path, func(p map[string]any) bool {
		return p["open_count"] == float64(1) && portField(p, 80, "listen_since") != nil
	})
	if !timeEqual(portField(ports, 80, "listen_since"), since) || !timeEqual(portField(ports, 80, "last_access"), accessAt) {
		t.Fatalf("client times: %v", portRow(ports, 80))
	}

	sampled := time.Date(2026, 12, 13, 1, 4, 0, 0, time.UTC)
	ev := store.AccessEvent{Port: 9000, Kind: "blacklist_drop", IP: "1.2.3.4", Samples: 1, SampleRate: 5,
		FirstSeen: sampled, LastSeen: sampled, ReceivedAt: sampled}
	if err := e.deps.Store.AddAccessEvents(t.Context(), id, []store.AccessEvent{ev}, 0, sampled, 0); err != nil {
		t.Fatal(err)
	}
	ports = waitPorts(t, adm, path, func(p map[string]any) bool {
		return timeEqual(portField(p, 9000, "last_access"), sampled.Format(time.RFC3339))
	})

	assertPortCameAndWent(t, adm, a, path)
	assertPortDelete(t, e, adm, a, id, path)
}

func assertPortCameAndWent(t *testing.T, adm *client, a *hubtest.Agent, path string) {
	t.Helper()
	a.Send("ports_report", map[string]any{"revision": 1, "ports": listenRows(true)})
	ports := waitPorts(t, adm, path, func(p map[string]any) bool {
		return p["open_count"] == float64(2) && portField(p, 77, "listen_since") != nil
	})
	if portField(ports, 80, "listen_since") == nil {
		t.Fatalf("existing start time was cleared: %v", portRow(ports, 80))
	}
	a.Send("ports_report", map[string]any{"revision": 1, "ports": listenRows(false)})
	ports = waitPorts(t, adm, path, func(p map[string]any) bool {
		row := portRow(p, 77)
		return row != nil && row["gone"] == true && row["open"] == false && portField(p, 77, "closed_at") != nil
	})
	if ports["open_count"] != float64(1) {
		t.Fatalf("open_count after close: %v", ports["open_count"])
	}
}

func listenRows(include77 bool) []any {
	rows := []any{
		map[string]any{"port": 80, "tcp": true, "open": true, "mode": "allow"},
		map[string]any{"port": 22, "open": false, "mode": "allow", "protected": true},
		map[string]any{"port": 9000, "open": false, "mode": "monitor", "configured": true},
	}
	if include77 {
		rows = append(rows, map[string]any{"port": 77, "tcp": true, "open": true, "mode": "allow"})
	}
	return rows
}

func assertPortDelete(t *testing.T, e *env, adm *client, a *hubtest.Agent, id, path string) {
	t.Helper()
	if code, body := adm.do("DELETE", path+"/80", nil, nil); code != 409 || !strings.Contains(body, "port_open") {
		t.Fatalf("delete open: %d %s", code, body)
	}
	if code, body := adm.do("DELETE", path+"/22", nil, nil); code != 400 || !strings.Contains(body, "protected_port") {
		t.Fatalf("delete protected: %d %s", code, body)
	}
	if code, body := adm.do("DELETE", path+"/77", nil, nil); code != 200 {
		t.Fatalf("delete gone: %d %s", code, body)
	}
	waitPorts(t, adm, path, func(p map[string]any) bool { return portRow(p, 77) == nil })
	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	assertConfiguredDeleted(t, adm, id, path)
}

func assertConfiguredDeleted(t *testing.T, adm *client, id, path string) {
	t.Helper()
	if code, body := adm.do("DELETE", path+"/9000", nil, nil); code != 200 {
		t.Fatalf("delete configured: %d %s", code, body)
	}
	var detail map[string]any
	adm.do("GET", "/api/web/clients/"+id, nil, &detail)
	pol := detail["policy"].(map[string]any)
	for _, item := range pol["ports"].([]any) {
		if item.(map[string]any)["port"] == float64(9000) {
			t.Fatalf("9000 still configured: %v", pol["ports"])
		}
	}
	var ports map[string]any
	adm.do("GET", path, nil, &ports)
	if ports["source"] != "server" || ports["open_count"] != nil || portRow(ports, 9000) != nil {
		t.Fatalf("offline after delete: %v", ports)
	}
	if portRow(ports, 8080) == nil {
		t.Fatalf("8080 should remain: %v", ports["ports"])
	}
}

func waitPorts(t *testing.T, adm *client, path string, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var ports map[string]any
	for time.Now().Before(deadline) {
		adm.do("GET", path, nil, &ports)
		if ok(ports) {
			return ports
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("ports not ready: %v", ports)
	return nil
}

func portNumbers(ports map[string]any) []float64 {
	list, _ := ports["ports"].([]any)
	out := make([]float64, 0, len(list))
	for _, item := range list {
		row, _ := item.(map[string]any)
		n, _ := row["port"].(float64)
		out = append(out, n)
	}
	return out
}

func portRow(ports map[string]any, port float64) map[string]any {
	list, _ := ports["ports"].([]any)
	for _, item := range list {
		row, _ := item.(map[string]any)
		if row["port"] == port {
			return row
		}
	}
	return nil
}

func portField(ports map[string]any, port float64, key string) any {
	row := portRow(ports, port)
	if row == nil {
		return nil
	}
	return row[key]
}

func timeEqual(got any, want string) bool {
	s, _ := got.(string)
	a, err1 := time.Parse(time.RFC3339, s)
	b, err2 := time.Parse(time.RFC3339, want)
	return err1 == nil && err2 == nil && a.Equal(b)
}
