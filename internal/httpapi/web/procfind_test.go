package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/store"
)

func TestProcFindAPI(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agentExtra("10.0.0.5", "m1", map[string]any{"sampling": true, "upgrade": true}, map[string]any{
		"commands": []string{"list", "proc_find", "upgrade"},
		"arch":     "amd64",
	})
	_, id2 := e.agent("10.0.0.6", "m2", nil)
	if code, body := adm.do("POST", "/api/web/clients/"+id+"/cmd", map[string]any{"cmd": "proc_find", "args": map[string]any{"names": []string{"R7 Agent"}}}, nil); code != 400 {
		t.Fatalf("single cmd: %d %s", code, body)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		cmd := respond(t, a, map[string]any{"ok": true, "result": map[string]any{
			"type": "proc_find",
			"results": []any{
				map[string]any{"name": "R7 Agent", "truncated": true, "procs": []any{
					map[string]any{"pid": 7, "ppid": 1, "name": "R7 Agent", "cmdline": "R7 Agent",
						"start_time": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)},
				}},
			},
		}})
		if cmd["cmd"] != "proc_find" || cmd["operator"] != "admin" {
			t.Errorf("cmd: %v", cmd)
		}
	}()
	var out hub.ProcFindReport
	code, body := adm.do("POST", "/api/web/proc-find", map[string]any{"names": []string{"R7 Agent"}}, &out)
	<-done
	if code != 200 || len(out.Names) != 1 || len(out.Machines) != 2 {
		t.Fatalf("%d %s", code, body)
	}
	assertProcFindAPI(t, out, id, id2)
	logs, _, err := e.deps.Store.QueryAudit(context.Background(), store.AuditFilter{Actor: "admin", Action: "proc_find"})
	if err != nil || len(logs) != 1 || !logs[0].OK || !strings.Contains(string(logs[0].Detail), "R7 Agent") {
		t.Fatalf("audit: %+v %v", logs, err)
	}
	if code, _ := adm.do("POST", "/api/web/proc-find", map[string]any{"names": []string{"a/b"}}, nil); code != 400 {
		t.Fatalf("bad name: %d", code)
	}
	if code, _ := e.login("bob").do("POST", "/api/web/proc-find", map[string]any{"names": []string{"R7 Agent"}}, nil); code != 403 {
		t.Fatalf("user: %d", code)
	}
}

func assertProcFindAPI(t *testing.T, out hub.ProcFindReport, id, id2 string) {
	t.Helper()
	byID := map[string]hub.ProcMachine{}
	for _, m := range out.Machines {
		byID[m.ClientID] = m
	}
	hit := byID[id]
	if hit.Status != "ok" || len(hit.Results) != 1 || !hit.Results[0].Running || hit.Results[0].Installed != "yes" || !hit.Results[0].Truncated {
		t.Fatalf("hit: %+v", hit)
	}
	if hit.Results[0].UptimeSecs == nil || *hit.Results[0].UptimeSecs < 3500 {
		t.Fatalf("uptime: %+v", hit.Results[0])
	}
	if byID[id2].Status != "unsupported" {
		t.Fatalf("old client: %+v", byID[id2])
	}
}
