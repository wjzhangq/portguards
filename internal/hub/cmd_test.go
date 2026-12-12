package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

type doResult struct {
	out Outcome
	err error
}

func (e *env) doAsync(id string, req string) chan doResult {
	r, err := policy.ParseCmd([]byte(req))
	if err != nil {
		e.t.Fatal(err)
	}
	ch := make(chan doResult, 1)
	go func() {
		out, err := e.hub.Do(context.Background(), id, "bob", r)
		ch <- doResult{out, err}
	}()
	return ch
}

// replyList answers the execution-check list command.
func replyList(t *testing.T, a *hubtest.Agent, rev int64, ports []any) {
	t.Helper()
	m := mustMsg(t)(a.Expect("cmd", wait))
	var cmd struct {
		Cmd      string `json:"cmd"`
		Revision int64  `json:"revision"`
	}
	if err := m.Decode(&cmd); err != nil || cmd.Cmd != "list" || cmd.Revision != 0 {
		t.Fatalf("list cmd: %s %v", m.Data, err)
	}
	if ports == nil {
		ports = []any{}
	}
	a.SendReply("cmd_result", "rl-"+m.ID, m.ID, map[string]any{"ok": true, "revision": rev,
		"result": map[string]any{"type": "ports", "ports": ports}})
}

func recvDo(t *testing.T, ch chan doResult) doResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(wait):
		t.Fatal("Do did not return")
	}
	return doResult{}
}

func (e *env) clientID(ip string) string {
	c, err := e.st.ClientByIP(context.Background(), ip)
	if err != nil {
		e.t.Fatal(err)
	}
	return c.ID
}

const cmdAdd = `{"cmd":"list_add","args":{"port":8080,"kind":"whitelist","target":{"ip":"10.0.2.0/24"},"comment":"vpn"}}`

func TestCmdOnlineSuccess(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	eventually(t, func() bool { return e.hub.conn(id).Ready() })
	ch := e.doAsync(id, cmdAdd)
	m := mustMsg(t)(a.Expect("cmd", wait))
	var cmd struct {
		Cmd      string         `json:"cmd"`
		Revision int64          `json:"revision"`
		Operator string         `json:"operator"`
		Args     map[string]any `json:"args"`
	}
	m.Decode(&cmd)
	if cmd.Cmd != "list_add" || cmd.Revision != 43 || cmd.Operator != "bob" || cmd.Args["comment"] != "vpn" || cmd.Args["force"] != false {
		t.Fatalf("cmd: %s", m.Data)
	}
	a.SendReply("cmd_result", "r1", m.ID, map[string]any{"ok": true, "revision": 43, "messages": []string{"added"}})
	replyList(t, a, 43, []any{
		map[string]any{"port": 8080, "mode": "deny", "configured": true, "whitelist": 2, "blacklist": 0,
			"public_whitelist": 0, "public_blacklist": 0},
		map[string]any{"port": 9000, "mode": "monitor", "configured": true, "whitelist": 0, "blacklist": 0,
			"public_whitelist": 0, "public_blacklist": 0},
	})
	r := recvDo(t, ch)
	if r.err != nil || r.out.Offline || r.out.Revision != 43 || r.out.Result.Messages[0] != "added" {
		t.Fatalf("%+v %v", r.out, r.err)
	}
	if r.out.PublicExecution.Status != policy.ExecApplied {
		t.Fatalf("public execution: %+v", r.out.PublicExecution)
	}
	for _, e := range r.out.Execution {
		if e.Status != policy.ExecApplied {
			t.Fatalf("execution: %+v", r.out.Execution)
		}
	}
	c, _ := e.st.ClientByID(context.Background(), id)
	p, _ := policy.Parse(c.Policy)
	if c.Revision != 43 || c.AppliedRevision != 43 || len(p.Port(8080).Whitelist) != 2 {
		t.Fatalf("stored: %+v", c)
	}
	logs, _, _ := e.st.QueryAudit(context.Background(), store.AuditFilter{Actor: "bob"})
	if len(logs) != 1 || logs[0].Action != "list_add" || !logs[0].OK {
		t.Fatalf("audit: %+v", logs)
	}
}

func TestCmdClientNeedForce(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	eventually(t, func() bool { return e.hub.conn(id).Ready() })
	ch := e.doAsync(id, `{"cmd":"list_add","args":{"port":8080,"kind":"whitelist","target":{"mac":"aa:bb:cc:dd:ee:09"}}}`)
	m := mustMsg(t)(a.Expect("cmd", wait))
	a.SendReply("cmd_result", "r1", m.ID, map[string]any{"ok": false, "revision": 42,
		"error": map[string]string{"code": "need_force", "message": "MAC not in ARP table"}})
	r := recvDo(t, ch)
	var eo *ErrorObj
	if !errors.As(r.err, &eo) || eo.Code != "need_force" || eo.Message != "MAC not in ARP table" {
		t.Fatalf("%v", r.err)
	}
	if c, _ := e.st.ClientByID(context.Background(), id); c.Revision != 42 {
		t.Fatal("failed cmd must not bump revision")
	}
}

func TestCmdServerSideValidation(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	r := recvDo(t, e.doAsync(id, `{"cmd":"set_mode","args":{"port":9000,"mode":"deny"}}`))
	if !policy.IsCode(r.err, policy.CodeNeedForce) {
		t.Fatalf("empty deny: %v", r.err)
	}
	r = recvDo(t, e.doAsync(id, `{"cmd":"set_mode","args":{"port":22,"mode":"deny","force":true}}`))
	if !policy.IsCode(r.err, policy.CodeProtectedPort) {
		t.Fatalf("protected: %v", r.err)
	}
	if m, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatalf("nothing should be sent, got %s", m.Type)
	}
}

func TestCmdRevisionMismatchResyncs(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	eventually(t, func() bool { return e.hub.conn(id).Ready() })
	ch := e.doAsync(id, cmdAdd)
	m := mustMsg(t)(a.Expect("cmd", wait))
	a.SendReply("cmd_result", "r1", m.ID, map[string]any{"ok": false, "revision": 50,
		"error": map[string]string{"code": "revision_mismatch", "message": "expected 51"}})
	if r := recvDo(t, ch); r.err == nil {
		t.Fatal("expected error")
	}
	e.syncOK(a, 42)
}

func TestCmdTimeoutResyncs(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.ReplyTimeout = 300 * time.Millisecond })
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	eventually(t, func() bool { return e.hub.conn(id).Ready() })
	ch := e.doAsync(id, cmdAdd)
	mustMsg(t)(a.Expect("cmd", wait))
	if r := recvDo(t, ch); !errors.Is(r.err, ErrTimeout) {
		t.Fatalf("%v", r.err)
	}
	e.syncOK(a, 42)
}

func TestCmdOfflineThenSync(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	a.Close()
	eventually(t, func() bool { return !e.hub.Online(id) })
	r := recvDo(t, e.doAsync(id, cmdAdd))
	if r.err != nil || !r.out.Offline || r.out.Revision != 43 {
		t.Fatalf("%+v %v", r.out, r.err)
	}
	if len(r.out.Execution) != 2 || r.out.Execution[0].Status != policy.ExecPending || r.out.PublicExecution.Status != policy.ExecPending {
		t.Fatalf("offline execution: %+v public %+v", r.out.Execution, r.out.PublicExecution)
	}
	c, _ := e.st.ClientByID(context.Background(), id)
	if c.Revision != 43 || c.AppliedRevision != 42 {
		t.Fatalf("pending sync: %+v", c)
	}
	b := e.dial()
	b.Send("hello", hello("10.0.0.5", "m1", 42, 126))
	mustMsg(t)(b.Expect("welcome", wait))
	p := e.syncOK(b, 43)
	if len(p.Port(8080).Whitelist) != 2 {
		t.Fatalf("%+v", p.Port(8080))
	}
}

func TestQueryCmd(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	ch := e.doAsync(id, `{"cmd":"samples","args":{"port":9000,"limit":10,"sort":"last_seen"}}`)
	m := mustMsg(t)(a.Expect("cmd", wait))
	var cmd map[string]any
	m.Decode(&cmd)
	if _, has := cmd["revision"]; has {
		t.Fatalf("query must not carry revision: %s", m.Data)
	}
	a.SendReply("cmd_result", "r", m.ID, map[string]any{"ok": true, "revision": 42,
		"result": map[string]any{"type": "samples", "total": 0, "samples": []any{}}})
	r := recvDo(t, ch)
	if r.err != nil || string(r.out.Result.Result) == "" {
		t.Fatalf("%+v %v", r.out, r.err)
	}
	a.Close()
	eventually(t, func() bool { return !e.hub.Online(id) })
	if r := recvDo(t, e.doAsync(id, `{"cmd":"samples","args":{}}`)); !errors.Is(r.err, ErrOffline) {
		t.Fatalf("offline query: %v", r.err)
	}
}

func TestUpdatePolicySyncs(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	ch := make(chan error, 1)
	go func() {
		_, err := e.hub.UpdatePolicy(context.Background(), id, "bob", func(p *policy.Policy) error {
			p.GatewayMACs = []string{"00:11:22:33:44:55"}
			return nil
		})
		ch <- err
	}()
	p := e.syncOK(a, 43)
	if len(p.GatewayMACs) != 1 {
		t.Fatalf("%+v", p)
	}
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	_, err := e.hub.UpdatePolicy(context.Background(), id, "bob", func(p *policy.Policy) error {
		p.DefaultMode = "bogus"
		return nil
	})
	if !policy.IsCode(err, policy.CodeInvalidArgument) {
		t.Fatalf("invalid policy accepted: %v", err)
	}
}

func TestDoLiveOffline(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	id := e.clientID("10.0.0.5")
	a.Close()
	eventually(t, func() bool { return !e.hub.Online(id) })
	r, _ := policy.ParseCmd([]byte(cmdAdd))
	if _, err := e.hub.DoLive(context.Background(), id, "bob", r); !errors.Is(err, ErrOffline) {
		t.Fatalf("%v", err)
	}
	if c, _ := e.st.ClientByID(context.Background(), id); c.Revision != 42 {
		t.Fatal("DoLive must not store offline changes")
	}
}
