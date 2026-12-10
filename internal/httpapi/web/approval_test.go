package web

import (
	"strings"
	"testing"
)

func TestApprovalEndpoints(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a := e.dialAgent("10.0.0.5", "m1", nil)
	id := pendingID(t, a)

	var list []map[string]any
	adm.do("GET", "/api/web/clients", nil, &list)
	if len(list) != 1 || list[0]["approval"] != "pending" || list[0]["online"] != true || list[0]["approved_at"] != nil {
		t.Fatalf("pending in list: %v", list)
	}
	base := "/api/web/clients/" + id
	if code, _ := e.login("bob").do("POST", base+"/approve", map[string]any{}, nil); code != 403 {
		t.Fatalf("normal user approve: %d", code)
	}
	if code, b := adm.do("POST", base+"/revoke", map[string]any{}, nil); code != 409 || !strings.Contains(b, "bad_state") {
		t.Fatalf("revoke pending: %d %s", code, b)
	}
	var out struct {
		Approval string `json:"approval"`
	}
	if code, b := adm.do("POST", base+"/approve", map[string]any{}, &out); code != 200 || out.Approval != "approved" {
		t.Fatalf("approve: %d %s", code, b)
	}
	expect(t, a, "welcome")
	if code, _ := adm.do("POST", base+"/reject", map[string]any{}, &out); code != 200 || out.Approval != "rejected" {
		t.Fatalf("reject: %d", code)
	}
	if code, _ := adm.do("POST", "/api/web/clients/agt_nope/approve", map[string]any{}, nil); code != 404 {
		t.Fatalf("missing: %d", code)
	}
	_, audit := adm.do("GET", "/api/web/audit?action=client_approve", nil, nil)
	if !strings.Contains(audit, "client_approve") || !strings.Contains(audit, "02:00:0a:00:00:05") {
		t.Fatalf("audit: %s", audit)
	}
}

func TestSSHEventsEndpoint(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	a, id := e.agent("10.0.0.5", "m1", map[string]any{"ssh_audit": true})
	a.Send("ssh_events", map[string]any{"dropped": 2, "events": []any{
		map[string]any{"seq": 1, "at": "2026-12-09T07:58:10Z", "result": "success", "user": "deploy",
			"src_ip": "10.0.0.20", "src_port": 51234, "method": "publickey", "key_fingerprint": "SHA256:x", "sshd_pid": 1},
		map[string]any{"seq": 2, "at": "2026-12-09T07:59:01Z", "result": "failure", "user": "admin",
			"src_ip": "203.0.113.7", "src_port": 40022, "method": "password", "reason": "invalid_user", "sshd_pid": 2},
	}})
	expect(t, a, "ssh_ack")
	var resp struct {
		Total   int              `json:"total"`
		Dropped int              `json:"dropped"`
		Events  []map[string]any `json:"events"`
	}
	path := "/api/web/clients/" + id + "/ssh-events"
	if code, b := adm.do("GET", path, nil, &resp); code != 200 || resp.Total != 2 || resp.Dropped != 2 || resp.Events[0]["user"] != "admin" {
		t.Fatalf("all: %d %s", code, b)
	}
	adm.do("GET", path+"?result=success&limit=10", nil, &resp)
	if resp.Total != 1 || resp.Events[0]["key_fingerprint"] != "SHA256:x" {
		t.Fatalf("filtered: %+v", resp)
	}
	if code, _ := adm.do("GET", path+"?result=maybe", nil, nil); code != 400 {
		t.Fatalf("bad result: %d", code)
	}
	if code, _ := adm.do("GET", path+"?from=yesterday", nil, nil); code != 400 {
		t.Fatalf("bad from: %d", code)
	}
	if code, _ := e.login("bob").do("GET", path, nil, nil); code != 403 {
		t.Fatalf("normal user: %d", code)
	}
}
