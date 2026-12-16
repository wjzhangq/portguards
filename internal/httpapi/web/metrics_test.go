package web

import (
	"testing"
	"time"
)

func TestMetricsListAndInterval(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agentExtra("10.0.0.5", "m1", nil, map[string]any{
		"commands": []string{"metrics", "metrics_interval"},
	})
	var list []map[string]any
	if code, body := adm.do("GET", "/api/web/metrics", nil, &list); code != 200 || len(list) != 1 {
		t.Fatalf("list %d %s", code, body)
	}
	if list[0]["client_id"] != id || list[0]["supports_metrics"] != true || list[0]["collected_at"] != nil {
		t.Fatalf("%v", list[0])
	}
	if code, body := adm.do("GET", "/api/web/clients/"+id+"/metrics", nil, nil); code != 404 {
		t.Fatalf("empty detail %d %s", code, body)
	}
	if code, body := adm.do("PUT", "/api/web/clients/"+id+"/metrics/interval", map[string]any{"secs": 60}, nil); code != 400 {
		t.Fatalf("bad interval %d %s", code, body)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		cmd := respond(t, a, map[string]any{"ok": true, "revision": 1})
		if cmd["cmd"] != "metrics_interval" {
			t.Errorf("cmd %v", cmd["cmd"])
		}
	}()
	var out map[string]any
	if code, body := adm.do("PUT", "/api/web/clients/"+id+"/metrics/interval", map[string]any{"secs": 300}, &out); code != 200 || out["offline"] != false {
		t.Fatalf("set %d %s", code, body)
	}
	<-done
	if code, body := adm.do("GET", "/api/web/metrics", nil, &list); code != 200 || list[0]["interval_secs"] != float64(300) {
		t.Fatalf("stored %d %s", code, body)
	}
}

func TestMetricsQuery(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agentExtra("10.0.0.5", "m1", nil, map[string]any{
		"commands": []string{"metrics", "metrics_interval"},
	})
	body := metricsPayload()
	body["type"] = "metrics"
	done := make(chan struct{})
	go func() {
		defer close(done)
		cmd := respond(t, a, map[string]any{"ok": true, "result": body})
		if cmd["cmd"] != "metrics" {
			t.Errorf("cmd %v", cmd["cmd"])
		}
	}()
	var view map[string]any
	if code, raw := adm.do("POST", "/api/web/clients/"+id+"/metrics/query", map[string]any{}, &view); code != 200 {
		t.Fatalf("query %d %s", code, raw)
	}
	<-done
	if view["load1"] != 0.5 || view["rx_bytes_today"] != float64(10) || view["gpu_usage"] != nil {
		t.Fatalf("%v", view)
	}
	if code, raw := adm.do("GET", "/api/web/clients/"+id+"/metrics", nil, &view); code != 200 || view["day"] != "2026-12-16" {
		t.Fatalf("detail %d %s", code, raw)
	}
}

func TestMetricsUnsupported(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	_, id := e.agent("10.0.0.6", "m2", nil)
	if code, body := adm.do("PUT", "/api/web/clients/"+id+"/metrics/interval", map[string]any{"secs": 300}, nil); code != 409 {
		t.Fatalf("interval %d %s", code, body)
	}
	if code, body := adm.do("POST", "/api/web/clients/"+id+"/metrics/query", map[string]any{}, nil); code != 409 {
		t.Fatalf("query %d %s", code, body)
	}
}

func metricsPayload() map[string]any {
	return map[string]any{
		"collected_at": time.Now().UTC().Format(time.RFC3339), "boot_id": "boot-1",
		"cpu":    map[string]any{"load1": 0.5, "load5": 0.4, "load15": 0.3, "usage": nil},
		"memory": map[string]any{"total_bytes": 8, "available_bytes": 2},
		"swap":   map[string]any{"total_bytes": 4, "free_bytes": 4},
		"disks": map[string]any{
			"hardware_bytes": 512, "read_bps": nil, "write_bps": nil,
			"filesystems":   []any{map[string]any{"mount": "/", "fstype": "ext4", "dev": "8:1", "size_bytes": 8, "used_bytes": 2, "avail_bytes": 5}},
			"block_devices": []any{map[string]any{"name": "sda", "size_bytes": 512}},
		},
		"network": map[string]any{
			"rx_bytes": 100, "tx_bytes": 50, "rx_bps": nil, "tx_bps": nil,
			"rx_bytes_today": 10, "tx_bytes_today": 4, "day": "2026-12-16",
			"nics": []any{map[string]any{"name": "eth0", "rx_bytes": 100, "tx_bytes": 50, "rx_bps": nil, "tx_bps": nil}},
		},
		"gpus": []any{},
	}
}
