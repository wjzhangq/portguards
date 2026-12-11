package hub

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

const wait = 3 * time.Second

type env struct {
	t   *testing.T
	hub *Hub
	st  *store.Store
	url string
}

func newEnv(t *testing.T, mod ...func(*Options)) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	opts := Options{StatsInterval: 60, HelloTimeout: 2 * time.Second, IdleTimeout: 60 * time.Second,
		PingInterval: 20 * time.Second, ReplyTimeout: 2 * time.Second}
	for _, m := range mod {
		m(&opts)
	}
	h := New(st, audit.New(st), opts)
	srv := httptest.NewServer(h)
	t.Cleanup(func() { h.Shutdown(); srv.Close() })
	return &env{t: t, hub: h, st: st, url: "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"}
}

func (e *env) dial() *hubtest.Agent {
	e.t.Helper()
	a, code, err := hubtest.Dial(context.Background(), e.url)
	if err != nil {
		e.t.Fatalf("dial: %d %v", code, err)
	}
	e.t.Cleanup(a.Close)
	return a
}

func hello(ip, machine string, rev, lastSeq int64) map[string]any {
	return map[string]any{"protocol": 1, "agent_version": "0.3.0", "hostname": "web-01", "client_ip": ip,
		"mac":        hubtest.MAC(ip),
		"machine_id": machine, "boot_id": "b1", "kernel": "6.12", "revision": rev, "last_seq": lastSeq,
		"arch": "amd64", "capabilities": map[string]any{"sampling": true, "rule_hits": true, "upgrade": true},
		"protected_ports": []int{22},
		"interfaces":      []any{map[string]any{"name": "eth0", "mac": hubtest.MAC(ip), "ipv4": []string{ip + "/24"}}}}
}

// mustMsg adapts a (Msg, error) result for inline use in tests.
func mustMsg(t *testing.T) func(hubtest.Msg, error) hubtest.Msg {
	return func(m hubtest.Msg, err error) hubtest.Msg {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
}

const localPolicy = `{"default_mode":"allow","ports":[{"port":8080,"mode":"deny","whitelist":[{"ip":"10.0.0.0/24"}]},{"port":9000,"mode":"monitor"}]}`

// approveNext expects pending for a new MAC, approves it and returns the
// pending message.
func (e *env) approveNext(a *hubtest.Agent) hubtest.Msg {
	e.t.Helper()
	m := mustMsg(e.t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if p.Status != "pending" || !strings.HasPrefix(p.ClientID, "agt_") {
		e.t.Fatalf("pending: %s", m.Data)
	}
	if _, err := e.hub.SetApproval(context.Background(), p.ClientID, "admin", ActionApprove); err != nil {
		e.t.Fatal(err)
	}
	return m
}

// join runs the first-connection approval and snapshot flow and returns a
// ready agent.
func (e *env) join(ip, machine string) *hubtest.Agent {
	t := e.t
	t.Helper()
	a := e.dial()
	hid := a.Send("hello", hello(ip, machine, 41, 125))
	if p := e.approveNext(a); p.ReplyTo != hid {
		t.Fatalf("pending reply_to=%s", p.ReplyTo)
	}
	w := mustMsg(t)(a.Expect("welcome", wait))
	var wel Welcome
	w.Decode(&wel)
	if w.ReplyTo != hid || !wel.SnapshotRequired || wel.AckedSeq != 125 || wel.StatsIntervalSecs != 60 || !strings.HasPrefix(wel.ClientID, "agt_") {
		t.Fatalf("welcome: %+v reply_to=%s", wel, w.ReplyTo)
	}
	a.Send("op", map[string]any{"seq": 126, "at": "2026-12-09T08:00:00Z", "source": "snapshot", "user": nil,
		"base_revision": 41, "policy": rawJSON(localPolicy)})
	var ack OpAck
	mustMsg(t)(a.Expect("op_ack", wait)).Decode(&ack)
	if ack.AckedSeq != 126 || ack.Revision != 42 || len(ack.Results) != 1 || !ack.Results[0].Accepted {
		t.Fatalf("snapshot ack: %+v", ack)
	}
	e.syncOK(a, 42)
	return a
}

// syncOK expects a sync with revision rev and acknowledges it.
func (e *env) syncOK(a *hubtest.Agent, rev int64) policy.Policy {
	e.t.Helper()
	m := mustMsg(e.t)(a.Expect("sync", wait))
	var s SyncMsg
	m.Decode(&s)
	if s.Revision != rev {
		e.t.Fatalf("sync revision %d want %d", s.Revision, rev)
	}
	a.SendReply("sync_result", "r-"+m.ID, m.ID, map[string]any{"ok": true, "revision": rev})
	p, err := policy.Parse(s.Policy)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func rawJSON(s string) any { return jsonRaw(s) }

type jsonRaw string

func (j jsonRaw) MarshalJSON() ([]byte, error) { return []byte(j), nil }

// eventually polls cond until it is true or the deadline passes.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met")
}
