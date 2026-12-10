package hub

import (
	"context"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func sshEvent(seq int64, result string) map[string]any {
	ev := map[string]any{"seq": seq, "at": "2026-12-09T07:58:10Z", "result": result, "user": "deploy",
		"src_ip": "10.0.0.20", "src_port": 51234, "method": "publickey", "sshd_pid": 30000 + seq}
	if result == "failure" {
		ev["method"], ev["reason"] = "password", "bad_password"
	} else {
		ev["key_fingerprint"] = "SHA256:3x9k"
	}
	return ev
}

func expectSSHAck(t *testing.T, a *hubtest.Agent, id string, want int64) {
	t.Helper()
	m := mustMsg(t)(a.Expect("ssh_ack", wait))
	var ack SSHAck
	m.Decode(&ack)
	if m.ReplyTo != id || ack.AckedSeq != want {
		t.Fatalf("ssh_ack: %s reply_to=%s want %d", m.Data, m.ReplyTo, want)
	}
}

func TestSSHEventsStoredAndAcked(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.join("10.0.0.5", "m1")
	c, _ := e.st.ClientByMAC(ctx, hubtest.MAC("10.0.0.5"))
	bad := sshEvent(3, "failure")
	bad["src_ip"] = "not-an-ip"
	id := a.Send("ssh_events", map[string]any{"dropped": 4,
		"events": []any{sshEvent(1, "success"), sshEvent(2, "failure"), bad}})
	expectSSHAck(t, a, id, 3) // the invalid event is dropped but acknowledged
	evs, total, _ := e.st.QuerySSHEvents(ctx, c.ID, store.SSHFilter{})
	if total != 2 {
		t.Fatalf("stored: %+v", evs)
	}
	// a retransmission is acknowledged again without duplicates
	id = a.Send("ssh_events", map[string]any{"events": []any{sshEvent(2, "failure")}})
	expectSSHAck(t, a, id, 2)
	if _, total, _ = e.st.QuerySSHEvents(ctx, c.ID, store.SSHFilter{}); total != 2 {
		t.Fatalf("duplicate stored: %d", total)
	}
	c, _ = e.st.ClientByID(ctx, c.ID)
	if c.SSHAckedSeq != 3 || c.SSHDropped != 4 {
		t.Fatalf("counters: %+v", c)
	}
	// oversized batches are refused
	many := make([]any, maxSSHBatch+1)
	for i := range many {
		many[i] = sshEvent(int64(10+i), "success")
	}
	id = a.Send("ssh_events", map[string]any{"events": many})
	if m := mustMsg(t)(a.Expect("error", wait)); m.ReplyTo != id || errorCode(t, m) != "invalid_argument" {
		t.Fatalf("oversized: %s", m.Data)
	}
}

func TestWelcomeCarriesSSHAckedSeq(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.join("10.0.0.5", "m1")
	id := a.Send("ssh_events", map[string]any{"events": []any{sshEvent(1, "success"), sshEvent(2, "success")}})
	expectSSHAck(t, a, id, 2)
	a.Close()
	c, _ := e.st.ClientByMAC(ctx, hubtest.MAC("10.0.0.5"))
	eventually(t, func() bool { return !e.hub.Online(c.ID) })

	b := e.dial()
	h := hello("10.0.0.5", "m1", 42, 126)
	h["ssh_last_seq"] = 5
	b.Send("hello", h)
	var wel Welcome
	mustMsg(t)(b.Expect("welcome", wait)).Decode(&wel)
	if wel.SSHAckedSeq != 2 {
		t.Fatalf("welcome ssh_acked_seq: %+v", wel)
	}
	e.syncOK(b, 42)
	b.Close()
	eventually(t, func() bool { return !e.hub.Online(c.ID) })

	// the client's SSH log restarted: the server accepts the lower numbering
	r := e.dial()
	h["ssh_last_seq"] = 0
	r.Send("hello", h)
	mustMsg(t)(r.Expect("welcome", wait)).Decode(&wel)
	if wel.SSHAckedSeq != 0 {
		t.Fatalf("restarted log: %+v", wel)
	}
}

func TestSSHEventValidation(t *testing.T) {
	now := time.Now()
	ok := SSHEvent{Seq: 1, At: "2026-12-09T07:58:10Z", Result: "success", User: "u", SrcIP: "::ffff:10.0.0.1",
		SrcPort: 22, Method: "publickey"}
	if se, valid := toStoreEvent(ok, now); !valid || se.SrcIP != "10.0.0.1" {
		t.Fatalf("valid event: %+v %v", se, valid)
	}
	cases := map[string]func(*SSHEvent){
		"seq":         func(e *SSHEvent) { e.Seq = 0 },
		"at":          func(e *SSHEvent) { e.At = "yesterday" },
		"result":      func(e *SSHEvent) { e.Result = "maybe" },
		"user":        func(e *SSHEvent) { e.User = string(make([]byte, maxSSHUser+1)) },
		"port":        func(e *SSHEvent) { e.SrcPort = 70000 },
		"method":      func(e *SSHEvent) { e.Method = "telepathy" },
		"no reason":   func(e *SSHEvent) { e.Result = "failure" },
		"ok reason":   func(e *SSHEvent) { e.Reason = "bad_key" },
		"fingerprint": func(e *SSHEvent) { e.KeyFingerprint = string(make([]byte, maxSSHFingerprint+1)) },
		"pid":         func(e *SSHEvent) { e.SSHDPid = -1 },
	}
	for name, mod := range cases {
		ev := ok
		mod(&ev)
		if _, valid := toStoreEvent(ev, now); valid {
			t.Errorf("%s: should be invalid", name)
		}
	}
}
