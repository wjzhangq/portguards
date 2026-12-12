package web

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestClientListAndDetail(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	_, id := e.agent("10.0.0.5", "m1", nil)
	b, id2 := e.agent("10.0.0.6", "m1", nil) // same machine_id: suspected duplicate
	b.Close()
	time.Sleep(100 * time.Millisecond)
	var list []map[string]any
	if code, body := adm.do("GET", "/api/web/clients", nil, &list); code != 200 || len(list) != 2 {
		t.Fatalf("%d %s", code, body)
	}
	byID := map[string]map[string]any{}
	for _, c := range list {
		byID[c["client_id"].(string)] = c
	}
	if byID[id]["online"] != true || byID[id]["sync_state"] != "synced" || byID[id]["hostname"] != "host-10.0.0.5" {
		t.Fatalf("online client: %v", byID[id])
	}
	if byID[id2]["online"] != false || len(byID[id2]["suspected_duplicates"].([]any)) != 1 {
		t.Fatalf("offline duplicate: %v", byID[id2])
	}
	var detail map[string]any
	adm.do("GET", "/api/web/clients/"+id, nil, &detail)
	if detail["policy"] == nil || detail["mac"] != "02:00:0a:00:00:05" || detail["approval"] != "approved" ||
		detail["approved_by"] != "admin" || detail["approved_at"] == nil {
		t.Fatalf("detail: %v", detail)
	}
	normal := e.login("bob")
	if code, _ := normal.do("GET", "/api/web/clients", nil, nil); code != 403 {
		t.Fatalf("normal user: %d", code)
	}
	if code, _ := adm.do("GET", "/api/web/clients/agt_nope", nil, nil); code != 404 {
		t.Fatalf("missing: %d", code)
	}
}

func TestClientPatchAndDelete(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", nil)
	if code, _ := adm.do("PATCH", "/api/web/clients/"+id, map[string]any{"remark": "db 主库", "self_service": true}, nil); code != 200 {
		t.Fatalf("patch: %d", code)
	}
	c, _ := e.deps.Store.ClientByID(context.Background(), id)
	if c.Remark != "db 主库" || !c.SelfService {
		t.Fatalf("%+v", c)
	}
	if code, _ := adm.do("DELETE", "/api/web/clients/"+id, nil, nil); code != 409 {
		t.Fatalf("delete online: %d", code)
	}
	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if code, _ := adm.do("DELETE", "/api/web/clients/"+id, nil, nil); code != 200 {
		t.Fatalf("delete offline: %d", code)
	}
}

func TestClientCmdAndPorts(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", nil)
	path := "/api/web/clients/" + id + "/cmd"

	// server-side need_force is returned without contacting the client
	code, body := adm.do("POST", path, map[string]any{"cmd": "set_mode", "args": map[string]any{"port": 9000, "mode": "deny"}}, nil)
	if code != 409 || !strings.Contains(body, "need_force") {
		t.Fatalf("need_force: %d %s", code, body)
	}
	// queries are not allowed through this endpoint
	if code, _ := adm.do("POST", path, map[string]any{"cmd": "samples", "args": map[string]any{}}, nil); code != 400 {
		t.Fatalf("query via cmd: %d", code)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		cmd := respond(t, a, map[string]any{"ok": true, "revision": 3, "messages": []string{"ok"}})
		if cmd["operator"] != "admin" {
			t.Errorf("operator: %v", cmd)
		}
		ackList(t, a, 3)
	}()
	var out map[string]any
	code, body = adm.do("POST", path, map[string]any{"cmd": "list_add", "args": map[string]any{"port": 8080,
		"kind": "whitelist", "target": map[string]any{"ip": "10.0.9.9"}, "comment": "x"}}, &out)
	<-done
	if code != 200 || out["offline"] != false || out["revision"].(float64) != 3 {
		t.Fatalf("list_add: %d %s", code, body)
	}

	// ports: live report wins while online
	a.Send("ports_report", map[string]any{"revision": 3, "ports": []any{map[string]any{"port": 22, "tcp": true, "open": true, "mode": "allow", "protected": true}}})
	time.Sleep(100 * time.Millisecond)
	var ports map[string]any
	adm.do("GET", "/api/web/clients/"+id+"/ports", nil, &ports)
	if ports["source"] != "live" || len(ports["ports"].([]any)) != 1 {
		t.Fatalf("live ports: %v", ports)
	}

	// port detail compares the live list with the stored one
	go respond(t, a, map[string]any{"ok": true, "revision": 3, "result": map[string]any{"type": "port", "port": 8080,
		"mode": "deny", "whitelist": []any{map[string]any{"ip": "10.0.0.0/24"}}}})
	var pd map[string]any
	adm.do("GET", "/api/web/clients/"+id+"/ports/8080", nil, &pd)
	if pd["pending"] != true || pd["live"] == nil {
		t.Fatalf("port detail: %v", pd)
	}

	// offline: stored policy is shown and changes are pending
	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	adm.do("GET", "/api/web/clients/"+id+"/ports", nil, &ports)
	if ports["source"] != "server" || len(ports["ports"].([]any)) != 2 {
		t.Fatalf("offline ports: %v", ports)
	}
	code, body = adm.do("POST", path, map[string]any{"cmd": "sample_disable", "args": map[string]any{"port": 9000}}, &out)
	if code != 200 || out["offline"] != true {
		t.Fatalf("offline cmd: %d %s", code, body)
	}
	var detail map[string]any
	adm.do("GET", "/api/web/clients/"+id, nil, &detail)
	if detail["sync_state"] != "pending" {
		t.Fatalf("sync_state: %v", detail["sync_state"])
	}
}

func TestClientPortsProcs(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", nil)
	path := "/api/web/clients/" + id + "/ports"
	a.Send("ports_report", map[string]any{"revision": 1, "ports": []any{
		map[string]any{"port": 22, "tcp": true, "open": true, "mode": "allow"},
		map[string]any{"port": 80, "tcp": true, "open": true, "mode": "allow"},
		map[string]any{"port": 9000, "tcp": true, "open": false, "mode": "deny"},
	}})
	time.Sleep(100 * time.Millisecond)

	// no procs_report yet (old client): procs is null
	var ports map[string]any
	adm.do("GET", path, nil, &ports)
	for _, p := range ports["ports"].([]any) {
		if v, ok := p.(map[string]any)["procs"]; !ok || v != nil {
			t.Fatalf("procs before report: %v", p)
		}
	}

	a.Send("procs_report", map[string]any{"truncated": true, "procs": []any{
		map[string]any{"port": 22, "proto": "tcp", "pid": 812, "ppid": 1, "name": "sshd", "cmdline": "sshd -D", "container": nil, "via_proxy": false},
		map[string]any{"port": 80, "proto": "tcp", "pid": 1500, "ppid": 1, "name": "nginx", "cmdline": "nginx", "container": nil, "via_proxy": false},
		map[string]any{"port": 80, "proto": "tcp", "pid": 2300, "ppid": 2200, "name": "docker-proxy", "cmdline": "docker-proxy", "container": "web", "via_proxy": true},
	}})
	time.Sleep(100 * time.Millisecond)
	adm.do("GET", path, nil, &ports)
	if ports["procs_truncated"] != true {
		t.Fatalf("procs_truncated: %v", ports)
	}
	byPort := map[float64][]any{}
	for _, p := range ports["ports"].([]any) {
		row := p.(map[string]any)
		procs, ok := row["procs"].([]any)
		if !ok {
			t.Fatalf("procs must be a list after report: %v", row)
		}
		byPort[row["port"].(float64)] = procs
	}
	if len(byPort[22]) != 1 || byPort[22][0].(map[string]any)["name"] != "sshd" {
		t.Fatalf("port 22: %v", byPort[22])
	}
	if len(byPort[80]) != 2 || byPort[80][1].(map[string]any)["via_proxy"] != true || byPort[80][1].(map[string]any)["container"] != "web" {
		t.Fatalf("port 80: %v", byPort[80])
	}
	if len(byPort[9000]) != 0 {
		t.Fatalf("port 9000: %v", byPort[9000])
	}

	// offline: stored policy rows carry procs: null
	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	adm.do("GET", path, nil, &ports)
	if ports["source"] != "server" {
		t.Fatalf("offline: %v", ports)
	}
	for _, p := range ports["ports"].([]any) {
		if v, ok := p.(map[string]any)["procs"]; !ok || v != nil {
			t.Fatalf("offline procs: %v", p)
		}
	}
}

func TestClientPolicyUpdate(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	_, id := e.agent("10.0.0.5", "m1", nil)
	path := "/api/web/clients/" + id + "/policy"
	if code, body := adm.do("PUT", path, map[string]any{"default_mode": "bogus"}, nil); code != 400 {
		t.Fatalf("bad mode: %d %s", code, body)
	}
	e.deps.Hub.Shutdown() // take the client offline so the update is stored only
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	var out map[string]any
	code, body := adm.do("PUT", path, map[string]any{"default_mode": "monitor", "gateway_macs": []string{"00:11:22:33:44:55"},
		"sample": map[string]any{"max_sources_per_port": 500, "max_age": "1d", "rate": 10}}, &out)
	if code != 200 || out["offline"] != true {
		t.Fatalf("%d %s", code, body)
	}
	c, _ := e.deps.Store.ClientByID(context.Background(), id)
	if !strings.Contains(string(c.Policy), `"default_mode":"monitor"`) || !strings.Contains(string(c.Policy), `"max_sources_per_port":500`) {
		t.Fatalf("%s", c.Policy)
	}
}
