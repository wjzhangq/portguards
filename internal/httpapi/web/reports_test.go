package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
)

func TestStatsEndpoint(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	_, id := e.agent("10.0.0.5", "m1", nil)
	now := time.Now().Truncate(time.Second)
	e.deps.Store.InsertStats(context.Background(), []store.StatRow{
		{ClientID: id, Port: 8080, TS: now.Add(-2 * time.Minute), BootID: "b", Allowed: 0},
		{ClientID: id, Port: 8080, TS: now.Add(-time.Minute), BootID: "b", Allowed: 120},
		{ClientID: id, Port: 9000, TS: now.Add(-time.Minute), BootID: "b", Allowed: 5},
	})
	var out struct {
		Series []struct {
			Port   int `json:"port"`
			Points []struct {
				Allowed float64 `json:"allowed"`
			} `json:"points"`
		} `json:"series"`
	}
	code, body := adm.do("GET", "/api/web/clients/"+id+"/stats?port=8080", nil, &out)
	if code != 200 || len(out.Series) != 1 || out.Series[0].Points[0].Allowed != 2 {
		t.Fatalf("%d %s", code, body)
	}
	from := now.Add(-90 * time.Second).UTC().Format(time.RFC3339)
	adm.do("GET", "/api/web/clients/"+id+"/stats?from="+from, nil, &out)
	// the 8080 point at now-1m is in range; its rate uses the earlier sample as baseline
	if len(out.Series) != 2 || len(out.Series[0].Points) != 1 || out.Series[0].Points[0].Allowed != 2 || len(out.Series[1].Points) != 0 {
		t.Fatalf("from filter: %+v", out)
	}
	if code, _ := adm.do("GET", "/api/web/clients/"+id+"/stats?from=yesterday", nil, nil); code != 400 {
		t.Fatalf("bad from: %d", code)
	}
}

func TestStatsIncludesPortsWithoutSamples(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", nil)
	accessAt := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	a.Send("ports_report", map[string]any{"revision": 1, "ports": []any{
		map[string]any{"port": 22, "tcp": true, "open": true, "mode": "allow", "protected": true, "last_access": accessAt},
	}})
	waitPorts(t, adm, "/api/web/clients/"+id+"/ports", func(p map[string]any) bool {
		return timeEqual(portField(p, 22, "last_access"), accessAt)
	})
	var out struct {
		Series []struct {
			Port       int    `json:"port"`
			LastAccess string `json:"last_access"`
			Points     []any  `json:"points"`
		} `json:"series"`
	}
	code, body := adm.do("GET", "/api/web/clients/"+id+"/stats", nil, &out)
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if len(out.Series) == 0 || out.Series[0].Port != 22 || out.Series[0].LastAccess == "" || len(out.Series[0].Points) != 0 {
		t.Fatalf("port 22 should lead with no samples: %+v", out.Series)
	}
	if !timeEqual(out.Series[0].LastAccess, accessAt) {
		t.Fatalf("last_access %q", out.Series[0].LastAccess)
	}
}

func TestSamplesEndpoint(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", nil)
	go func() {
		cmd := respond(t, a, map[string]any{"ok": true, "revision": 2, "result": map[string]any{"type": "samples", "total": 1,
			"samples": []any{map[string]any{"port": 9000, "ip": "10.1.1.1", "mac": nil, "count": 3}}}})
		args := cmd["args"].(map[string]any)
		if cmd["cmd"] != "samples" || args["port"] != 9000.0 || args["limit"] != 50.0 || args["offset"] != 100.0 || args["sort"] != "last_seen" {
			t.Errorf("cmd %v", cmd)
		}
	}()
	var out map[string]any
	code, body := adm.do("GET", "/api/web/clients/"+id+"/samples?port=9000&limit=50&offset=100&sort=last_seen", nil, &out)
	if code != 200 || out["total"] != 1.0 {
		t.Fatalf("%d %s", code, body)
	}
	for _, q := range []string{"limit=6000", "sort=size", "offset=-1", "port=70000"} {
		if code, _ := adm.do("GET", "/api/web/clients/"+id+"/samples?"+q, nil, nil); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if code, _ := adm.do("GET", "/api/web/clients/"+id+"/samples", nil, nil); code != 503 {
		t.Fatalf("offline: %d", code)
	}
}

func TestAuditEndpointAndAlert(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	_, id := e.agent("10.0.0.5", "m1", nil)
	e.deps.Audit.Log(context.Background(), audit.Entry{Actor: "carol", ClientID: id, Action: "list_add", OK: true})
	var out struct {
		Total int              `json:"total"`
		Items []map[string]any `json:"items"`
	}
	code, body := adm.do("GET", "/api/web/audit?actor=carol", nil, &out)
	if code != 200 || out.Total != 1 || out.Items[0]["action"] != "list_add" {
		t.Fatalf("%d %s", code, body)
	}
	adm.do("GET", "/api/web/audit?client_id="+id+"&limit=1", nil, &out)
	if out.Total < 2 || len(out.Items) != 1 {
		t.Fatalf("client filter: %+v", out)
	}
	if code, _ := e.login("bob").do("GET", "/api/web/audit", nil, nil); code != 403 {
		t.Fatalf("non-admin: %d", code)
	}

	e.deps.Store.UpdateClientFields(context.Background(), id, store.Fields{"alert": "nft failed"})
	if code, _ := adm.do("PATCH", "/api/web/clients/"+id, map[string]any{"clear_alert": true}, nil); code != 200 {
		t.Fatalf("clear alert: %d", code)
	}
	c, _ := e.deps.Store.ClientByID(context.Background(), id)
	if c.Alert != "" {
		t.Fatalf("alert %q", c.Alert)
	}
	_, body = adm.do("GET", "/api/web/audit?action=client_update", nil, nil)
	if !strings.Contains(body, "clear_alert") {
		t.Fatalf("%s", body)
	}
}
