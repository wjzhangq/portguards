package web

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/reports"
)

type homeResp struct {
	IP       string `json:"ip"`
	MAC      string `json:"mac"`
	Accesses []struct {
		ID          int64      `json:"id"`
		Port        int        `json:"port"`
		TargetType  string     `json:"target_type"`
		TargetValue string     `json:"target_value"`
		Status      string     `json:"status"`
		AutoRenew   bool       `json:"auto_renew"`
		LastHitAt   *time.Time `json:"last_hit_at"`
		ExpiresAt   time.Time  `json:"expires_at"`
	} `json:"accesses"`
}

// selfEnv has one online self-service client at 10.0.1.5 and user alice at 10.0.2.8.
func selfEnv(t *testing.T, caps map[string]any) (*env, *hubtest.Agent, string, *client) {
	e := newEnv(t)
	a, id := e.agent("10.0.1.5", "m1", caps)
	adm := e.login("admin")
	if code, body := adm.do("PATCH", "/api/web/clients/"+id, map[string]any{"self_service": true}, nil); code != 200 {
		t.Fatalf("enable self-service: %d %s", code, body)
	}
	u := e.login("alice")
	u.xff = "10.0.2.8"
	return e, a, id, u
}

// ok answers the next cmd successfully and returns it.
func ok(t *testing.T, a *hubtest.Agent) map[string]any {
	t.Helper()
	m := expect(t, a, "cmd")
	var cmd map[string]any
	json.Unmarshal(m.Data, &cmd)
	a.SendReply("cmd_result", "r-"+m.ID, m.ID, map[string]any{"ok": true, "revision": cmd["revision"]})
	rev, _ := cmd["revision"].(float64)
	ackList(t, a, int64(rev))
	return cmd
}

func TestSelfServiceListing(t *testing.T) {
	e, _, id, u := selfEnv(t, nil)
	var srv struct {
		Servers []struct {
			ClientID string `json:"client_id"`
			ClientIP string `json:"client_ip"`
			Name     string `json:"name"`
		} `json:"servers"`
	}
	u.do("GET", "/api/web/self/servers", nil, &srv)
	if len(srv.Servers) != 1 || srv.Servers[0].ClientIP != "10.0.1.5" || srv.Servers[0].Name != "host-10.0.1.5" {
		t.Fatalf("servers: %+v", srv)
	}
	var ports struct {
		IP    string `json:"ip"`
		Ports []struct {
			Port    int  `json:"port"`
			MacOnly bool `json:"mac_only"`
		} `json:"ports"`
	}
	u.do("GET", "/api/web/self/servers/"+id+"/ports", nil, &ports)
	if ports.IP != "10.0.2.8" || len(ports.Ports) != 1 || ports.Ports[0].Port != 8080 {
		t.Fatalf("ports: %+v", ports)
	}
	// a client without self-service is invisible
	_, id2 := e.agent("10.0.1.6", "m2", nil)
	if code, _ := u.do("GET", "/api/web/self/servers/"+id2+"/ports", nil, nil); code != 404 {
		t.Fatalf("non self-service client: %d", code)
	}
	u.do("GET", "/api/web/self/servers", nil, &srv)
	if len(srv.Servers) != 1 {
		t.Fatalf("servers: %+v", srv)
	}
}

func TestSelfServiceCovered(t *testing.T) {
	_, _, id, u := selfEnv(t, nil)
	u.xff = "10.0.0.8" // inside the existing 10.0.0.0/24 rule
	code, body := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080}, nil)
	if code != 409 || !strings.Contains(body, "already_covered") || !strings.Contains(body, "10.0.0.0/24") {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 9000}, nil); code != 400 {
		t.Fatalf("monitor port must be refused: %d", code)
	}
}

func TestSelfServiceApplyMACAndRevoke(t *testing.T) {
	e, a, id, u := selfEnv(t, nil)
	// MAC lookup: the poller queries samples of monitor port 9000
	done := make(chan struct{})
	go func() { e.deps.Self.PollMacsOnce(context.Background()); close(done) }()
	m := expect(t, a, "cmd")
	if !strings.Contains(string(m.Data), `"samples"`) || !strings.Contains(string(m.Data), `"last_seen"`) {
		t.Fatalf("poll cmd: %s", m.Data)
	}
	a.SendReply("cmd_result", "r", m.ID, map[string]any{"ok": true, "revision": 2, "result": map[string]any{
		"type": "samples", "total": 2, "samples": []map[string]any{
			{"port": 9000, "ip": "10.0.2.8", "mac": "AA:BB:CC:DD:EE:01", "count": 3, "last_seen": time.Now().UTC()},
			{"port": 9000, "ip": "10.0.2.9", "mac": nil, "count": 3, "last_seen": time.Now().UTC()},
		}}})
	<-done

	var h homeResp
	u.do("GET", "/api/web/self/home", nil, &h)
	if h.IP != "10.0.2.8" || h.MAC != "aa:bb:cc:dd:ee:01" || len(h.Accesses) != 0 {
		t.Fatalf("home: %+v", h)
	}

	type res struct {
		code int
		body string
	}
	ch := make(chan res, 1)
	go func() {
		c, b := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080, "use_mac": true}, nil)
		ch <- res{c, b}
	}()
	cmd := ok(t, a)
	args := cmd["args"].(map[string]any)
	if cmd["cmd"] != "list_add" || cmd["operator"] != "alice" || args["comment"] != "self-service:alice" ||
		args["force"] != false || args["target"].(map[string]any)["mac"] != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("cmd: %+v", cmd)
	}
	if r := <-ch; r.code != 200 {
		t.Fatalf("apply: %d %s", r.code, r.body)
	}
	u.do("GET", "/api/web/self/home", nil, &h)
	if len(h.Accesses) != 1 || h.Accesses[0].TargetType != "mac" || h.Accesses[0].Status != "active" || !h.Accesses[0].AutoRenew {
		t.Fatalf("home: %+v", h)
	}
	firstExp := h.Accesses[0].ExpiresAt

	// a second identical request is covered
	if code, _ := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080, "use_mac": true}, nil); code != 409 {
		t.Fatalf("duplicate: %d", code)
	}

	// rule hits renew the application
	hit := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	e.deps.Self.OnRuleHits(id, []reports.RuleHit{{Port: 8080, Kind: "whitelist",
		Target: policy.Target{MAC: "aa:bb:cc:dd:ee:01"}, LastHit: hit}})
	u.do("GET", "/api/web/self/home", nil, &h)
	if h.Accesses[0].LastHitAt == nil || !h.Accesses[0].LastHitAt.Equal(hit) || !h.Accesses[0].ExpiresAt.After(firstExp) {
		t.Fatalf("renew: %+v", h.Accesses[0])
	}

	// another user cannot revoke it
	bob := e.login("bob")
	appID := h.Accesses[0].ID
	if code, _ := bob.do("DELETE", "/api/web/self/applications/"+strconv.FormatInt(appID, 10), nil, nil); code != 404 {
		t.Fatalf("foreign revoke: %d", code)
	}
	go func() {
		c, b := u.do("DELETE", "/api/web/self/applications/"+strconv.FormatInt(appID, 10), nil, nil)
		ch <- res{c, b}
	}()
	cmd = ok(t, a)
	if cmd["cmd"] != "list_rm" || !strings.Contains(jsonString(cmd["args"]), "aa:bb:cc:dd:ee:01") {
		t.Fatalf("revoke cmd: %+v", cmd)
	}
	if r := <-ch; r.code != 200 {
		t.Fatalf("revoke: %d %s", r.code, r.body)
	}
	u.do("GET", "/api/web/self/home", nil, &h)
	if len(h.Accesses) != 0 {
		t.Fatalf("after revoke: %+v", h)
	}
}

func TestSelfServiceIPApplyRejectedAndOffline(t *testing.T) {
	e, a, id, u := selfEnv(t, nil)
	// no MAC known: use_mac is refused
	if code, body := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080, "use_mac": true}, nil); code != 400 {
		t.Fatalf("no mac: %d %s", code, body)
	}
	ch := make(chan int, 1)
	var body string
	go func() {
		c, b := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080}, nil)
		body = b
		ch <- c
	}()
	m := expect(t, a, "cmd")
	a.SendReply("cmd_result", "r", m.ID, map[string]any{"ok": false, "revision": 2,
		"error": map[string]any{"code": "need_force", "message": "would cut sessions"}})
	if c := <-ch; c != 409 || !strings.Contains(body, "need_force") {
		t.Fatalf("rejected: %d %s", c, body)
	}
	if n, _ := e.deps.Store.ApplicationsByUser(context.Background(), "alice"); len(n) != 0 {
		t.Fatal("failed apply must not create a record")
	}

	a.Close()
	deadline := time.Now().Add(3 * time.Second)
	for e.deps.Hub.Online(id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	c0, _ := e.deps.Store.ClientByID(context.Background(), id)
	code, b := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080}, nil)
	if code != 503 || !strings.Contains(b, "已离线") {
		t.Fatalf("offline: %d %s", code, b)
	}
	if c1, _ := e.deps.Store.ClientByID(context.Background(), id); c1.Revision != c0.Revision {
		t.Fatal("offline apply must not change the policy")
	}
}

func TestSelfServiceExpiryAndAdminRemoval(t *testing.T) {
	e, a, id, u := selfEnv(t, nil)
	apply := func(ip string) {
		u.xff = ip
		ch := make(chan int, 1)
		go func() {
			c, _ := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080}, nil)
			ch <- c
		}()
		ok(t, a)
		if c := <-ch; c != 200 {
			t.Fatalf("apply %s: %d", ip, c)
		}
	}
	apply("10.0.2.8")
	apply("10.0.2.9")

	// admin removes the 10.0.2.9 rule: its record goes away
	adm := e.login("admin")
	ch := make(chan int, 1)
	go func() {
		c, _ := adm.do("POST", "/api/web/clients/"+id+"/cmd", map[string]any{"cmd": "list_rm",
			"args": map[string]any{"port": 8080, "kind": "whitelist", "sel": map[string]any{"value": map[string]any{"ip": "10.0.2.9"}}}}, nil)
		ch <- c
	}()
	ok(t, a)
	if c := <-ch; c != 200 {
		t.Fatalf("admin list_rm: %d", c)
	}
	apps, _ := e.deps.Store.ApplicationsByUser(context.Background(), "alice")
	if len(apps) != 1 || apps[0].TargetValue != "10.0.2.8" {
		t.Fatalf("apps after admin removal: %+v", apps)
	}

	// expiry removes the remaining one with operator system
	e.deps.Self.SetClock(func() time.Time { return time.Now().Add(400 * 24 * time.Hour) })
	done := make(chan struct{})
	go func() { e.deps.Self.ExpireOnce(context.Background()); close(done) }()
	cmd := ok(t, a)
	if cmd["cmd"] != "list_rm" || cmd["operator"] != "system" {
		t.Fatalf("expire cmd: %+v", cmd)
	}
	<-done
	if apps, _ := e.deps.Store.ApplicationsByUser(context.Background(), "alice"); len(apps) != 0 {
		t.Fatalf("expired: %+v", apps)
	}
}

func TestSelfServiceNoRuleHitsNeverExpires(t *testing.T) {
	e, a, id, u := selfEnv(t, map[string]any{"sampling": true})
	ch := make(chan int, 1)
	go func() {
		c, _ := u.do("POST", "/api/web/self/applications", map[string]any{"client_id": id, "port": 8080}, nil)
		ch <- c
	}()
	ok(t, a)
	if c := <-ch; c != 200 {
		t.Fatalf("apply: %d", c)
	}
	var h homeResp
	u.do("GET", "/api/web/self/home", nil, &h)
	if len(h.Accesses) != 1 || h.Accesses[0].AutoRenew {
		t.Fatalf("home: %+v", h)
	}
	e.deps.Self.SetClock(func() time.Time { return time.Now().Add(400 * 24 * time.Hour) })
	e.deps.Self.ExpireOnce(context.Background())
	if apps, _ := e.deps.Store.ApplicationsByUser(context.Background(), "alice"); len(apps) != 1 {
		t.Fatal("client without rule_hits must not expire applications")
	}

	// deleting the user revokes their applications
	adm := e.login("admin")
	go func() {
		c, _ := adm.do("DELETE", "/api/web/users/alice", nil, nil)
		ch <- c
	}()
	cmd := ok(t, a)
	if cmd["cmd"] != "list_rm" {
		t.Fatalf("user delete cmd: %+v", cmd)
	}
	if c := <-ch; c != 200 {
		t.Fatalf("delete user: %d", c)
	}
	if apps, _ := e.deps.Store.ApplicationsByUser(context.Background(), "alice"); len(apps) != 0 {
		t.Fatal("user deletion must revoke applications")
	}
}

func jsonString(v any) string { b, _ := json.Marshal(v); return string(b) }
