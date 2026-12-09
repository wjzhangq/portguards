package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
	"github.com/wjzhangq/portguards/internal/token"
)

func (e *env) apiToken(itcode string, expires time.Time) (string, int64) {
	e.t.Helper()
	tok := token.New()
	id, err := e.deps.Store.CreateAPIToken(context.Background(), "ci", token.Hash(tok), itcode, expires)
	if err != nil {
		e.t.Fatal(err)
	}
	return tok, id
}

func (e *env) api(method, path, tok string, out any) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		json.Unmarshal(raw, out)
	}
	return resp.StatusCode, string(raw)
}

func TestAPIv1Auth(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if code, body := e.api("GET", "/api/v1/clients", "", nil); code != 401 || !strings.Contains(body, "unauthenticated") {
		t.Fatalf("no token: %d %s", code, body)
	}
	if code, _ := e.api("GET", "/api/v1/clients", "sk_bogus", nil); code != 401 {
		t.Fatalf("bad token: %d", code)
	}
	tok, id := e.apiToken("admin", time.Time{})
	if code, body := e.api("GET", "/api/v1/clients", tok, nil); code != 200 {
		t.Fatalf("valid: %d %s", code, body)
	}
	if code, _ := e.api("POST", "/api/v1/clients", tok, nil); code != 405 {
		t.Fatalf("POST: %d", code)
	}
	if code, _ := e.api("DELETE", "/api/v1/clients/x", tok, nil); code != 405 {
		t.Fatalf("DELETE: %d", code)
	}
	if code, _ := e.api("GET", "/api/v1/nope", tok, nil); code != 404 {
		t.Fatalf("unknown: %d", code)
	}
	// the web session cookie is not accepted here
	adm := e.login("admin")
	if code, _ := adm.do("GET", "/api/v1/clients", nil, nil); code != 401 {
		t.Fatalf("cookie on v1: %d", code)
	}
	// and the API token is not accepted on the web API
	if code, _ := e.api("GET", "/api/web/clients", tok, nil); code != 401 {
		t.Fatalf("token on web: %d", code)
	}

	// every call is audited as the bound admin
	entries, _, _ := e.deps.Store.QueryAudit(ctx, store.AuditFilter{Action: "api_call"})
	if len(entries) == 0 || entries[0].Actor != "admin" {
		t.Fatalf("audit: %+v", entries)
	}
	if tk, _ := e.deps.Store.APITokenByID(ctx, id); tk.LastUsedAt.IsZero() {
		t.Fatal("last_used_at not touched")
	}

	expired, _ := e.apiToken("admin", time.Now().Add(-time.Minute))
	if code, _ := e.api("GET", "/api/v1/clients", expired, nil); code != 401 {
		t.Fatalf("expired: %d", code)
	}
	e.deps.Store.SetAPITokenStatus(ctx, id, store.TokenRevoked)
	if code, _ := e.api("GET", "/api/v1/clients", tok, nil); code != 401 {
		t.Fatalf("revoked: %d", code)
	}

	// bound user lost admin rights
	e.deps.Store.CreateUser(ctx, "carol", true)
	ct, _ := e.apiToken("carol", time.Time{})
	e.deps.Store.SetAdmin(ctx, "carol", false)
	if code, _ := e.api("GET", "/api/v1/clients", ct, nil); code != 403 {
		t.Fatalf("demoted: %d", code)
	}
	e.deps.Store.DeleteUser(ctx, "carol")
	if code, _ := e.api("GET", "/api/v1/clients", ct, nil); code != 403 {
		t.Fatalf("deleted user: %d", code)
	}
}

func TestAPIv1Endpoints(t *testing.T) {
	e := newEnv(t)
	tok, _ := e.apiToken("admin", time.Now().Add(time.Hour))
	a, id := e.agent("10.0.1.5", "m1", nil)

	var list []map[string]any
	if code, body := e.api("GET", "/api/v1/clients", tok, &list); code != 200 || len(list) != 1 || list[0]["client_id"] != id {
		t.Fatalf("clients: %d %s", code, body)
	}
	var one map[string]any
	if code, _ := e.api("GET", "/api/v1/clients/"+id, tok, &one); code != 200 || one["client_ip"] != "10.0.1.5" {
		t.Fatalf("client: %d %+v", code, one)
	}
	if code, body := e.api("GET", "/api/v1/clients/"+id+"/ports", tok, nil); code != 200 || !strings.Contains(body, "8080") {
		t.Fatalf("ports: %d %s", code, body)
	}
	type res struct {
		code int
		body string
	}
	pc := make(chan res, 1)
	go func() { c, b := e.api("GET", "/api/v1/clients/"+id+"/ports/8080", tok, nil); pc <- res{c, b} }()
	if cmd := respond(t, a, map[string]any{"ok": true, "revision": 2}); cmd["cmd"] != "config_get" {
		t.Fatalf("port detail cmd: %+v", cmd)
	}
	if r := <-pc; r.code != 200 || !strings.Contains(r.body, "10.0.0.0/24") {
		t.Fatalf("port: %d %s", r.code, r.body)
	}
	if code, body := e.api("GET", "/api/v1/clients/"+id+"/stats", tok, nil); code != 200 {
		t.Fatalf("stats: %d %s", code, body)
	}

	ch := make(chan int, 1)
	go func() { c, _ := e.api("GET", "/api/v1/clients/"+id+"/samples?port=9000", tok, nil); ch <- c }()
	m := expect(t, a, "cmd")
	a.SendReply("cmd_result", "r", m.ID, map[string]any{"ok": true, "revision": 2,
		"result": map[string]any{"type": "samples", "total": 0, "samples": []any{}}})
	if c := <-ch; c != 200 {
		t.Fatalf("samples: %d", c)
	}

	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if code, _ := e.api("GET", "/api/v1/clients/"+id+"/samples", tok, nil); code != 503 {
		t.Fatalf("offline samples: %d", code)
	}
	if code, _ := e.api("GET", "/api/v1/clients/agt_missing", tok, nil); code != 404 {
		t.Fatalf("missing client: %d", code)
	}
}
