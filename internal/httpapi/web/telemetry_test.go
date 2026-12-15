package web

import "testing"

func TestTelemetryEndpoints(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agentExtra("10.0.0.8", "m-tel", map[string]any{"access_events": true}, map[string]any{
		"gateway_macs": []string{"AA-BB-CC-DD-EE-01"},
		"docker_nets":  []string{"172.17.0.1/16"},
	})
	a.Send("samples_events", map[string]any{"dropped": 2, "events": []any{
		map[string]any{"port": 9000, "ip": "198.51.100.23", "count": 4, "blacklisted": 1,
			"first_seen": "2026-12-09T08:00:10Z", "last_seen": "2026-12-09T08:00:55Z"},
		map[string]any{"port": 1, "ip": "nope", "count": 1, "blacklisted": 0,
			"first_seen": "2026-12-09T08:00:10Z", "last_seen": "2026-12-09T08:00:55Z"},
	}})
	a.Send("sessions_report", map[string]any{"ports": []any{
		map[string]any{"port": 9000, "tcp_established": 3, "udp": 1, "sources": 2},
	}})
	a.Send("egress_summary", map[string]any{"interval_secs": 60, "new_tcp": 4, "new_udp": 1, "established": 2,
		"by_dport": []any{map[string]any{"dport": 443, "new_tcp": 4, "new_udp": 0, "established": 2}}})
	a.Send("sampling_health", map[string]any{"available": true, "nflog_group": 3, "access_rate": 5,
		"access_events_enabled": true, "overruns": 7})
	a.Send("event", map[string]any{"event": "topology_changed", "gateway_macs": []string{"00:00:5e:00:01:01"},
		"docker_nets": []string{"10.1.0.0/16"}})
	a.Send("ssh_events", map[string]any{"events": []any{}})
	expect(t, a, "ssh_ack")

	var samples struct {
		Total   int              `json:"total"`
		Dropped int              `json:"dropped"`
		Events  []map[string]any `json:"events"`
	}
	path := "/api/web/clients/" + id
	if code, b := adm.do("GET", path+"/sample-events", nil, &samples); code != 200 || samples.Total != 1 || samples.Dropped != 2 ||
		samples.Events[0]["ip"] != "198.51.100.23" || samples.Events[0]["blacklisted"] != float64(1) {
		t.Fatalf("samples: %d %s", code, b)
	}

	var ports struct {
		Ports []map[string]any `json:"ports"`
	}
	if code, b := adm.do("GET", path+"/ports", nil, &ports); code != 200 {
		t.Fatalf("ports: %d %s", code, b)
	}
	var found bool
	for _, row := range ports.Ports {
		if row["port"] == float64(9000) && row["tcp_established"] == float64(3) && row["udp_flows"] == float64(1) && row["session_sources"] == float64(2) {
			found = true
		}
	}
	if !found {
		t.Fatalf("session counts missing: %+v", ports.Ports)
	}

	var access struct {
		Health map[string]any `json:"sampling_health"`
	}
	if code, b := adm.do("GET", path+"/access-events", nil, &access); code != 200 || access.Health["overruns"] != float64(7) ||
		access.Health["available"] != true || access.Health["nflog_group"] != float64(3) {
		t.Fatalf("health: %d %s", code, b)
	}

	var egress struct {
		Summary map[string]any `json:"summary"`
	}
	if code, b := adm.do("GET", path+"/egress-events?kind=long_conn", nil, &egress); code != 200 || egress.Summary["new_tcp"] != float64(4) ||
		egress.Summary["interval_secs"] != float64(60) {
		t.Fatalf("summary: %d %s", code, b)
	}

	var client struct {
		Gateway []string `json:"gateway_macs"`
		Nets    []string `json:"docker_nets"`
	}
	if code, b := adm.do("GET", path, nil, &client); code != 200 || len(client.Gateway) != 1 || client.Gateway[0] != "00:00:5e:00:01:01" ||
		len(client.Nets) != 1 || client.Nets[0] != "10.1.0.0/16" {
		t.Fatalf("client topology: %d %s %+v", code, b, client)
	}
	if code, _ := e.login("bob").do("GET", path+"/sample-events", nil, nil); code != 403 {
		t.Fatalf("normal user: %d", code)
	}
}
