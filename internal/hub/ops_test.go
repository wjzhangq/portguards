package hub

import (
	"context"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func pgctlOp(seq, base int64, req string) map[string]any {
	return map[string]any{"seq": seq, "at": "2026-12-09T09:00:00Z", "source": "pgctl", "user": "alice",
		"base_revision": base, "request": rawJSON(req)}
}

const addWL = `{"cmd":"list_add","port":8080,"kind":"whitelist","target":{"ip":"10.0.1.5"},"keep_established":false,"force":false}`

func TestReconnectCatchUp(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	a.Close()
	eventually(t, func() bool { c, _ := e.st.ClientByIP(context.Background(), "10.0.0.5"); return !e.hub.Online(c.ID) })

	// offline: two local ops, the second rejected (blacklist on a deny port)
	b := e.dial()
	b.Send("hello", hello("10.0.0.5", "m1", 42, 128))
	var wel Welcome
	mustMsg(t)(b.Expect("welcome", wait)).Decode(&wel)
	if wel.AckedSeq != 126 || wel.SnapshotRequired {
		t.Fatalf("welcome: %+v", wel)
	}
	b.Send("op", pgctlOp(127, 42, addWL))
	b.Send("op", pgctlOp(128, 43, `{"cmd":"list_add","port":8080,"kind":"blacklist","target":{"ip":"1.1.1.1"},"keep_established":false,"force":false}`))
	var ack OpAck
	mustMsg(t)(b.Expect("op_ack", wait)).Decode(&ack)
	if ack.AckedSeq != 127 || ack.Revision != 43 || !ack.Results[0].Accepted {
		t.Fatalf("ack 127: %+v", ack)
	}
	mustMsg(t)(b.Expect("op_ack", wait)).Decode(&ack)
	if ack.AckedSeq != 128 || ack.Revision != 43 || ack.Results[0].Accepted || ack.Results[0].Reason == "" {
		t.Fatalf("ack 128: %+v", ack)
	}
	p := e.syncOK(b, 43)
	if len(p.Port(8080).Whitelist) != 2 {
		t.Fatalf("merged policy: %+v", p.Port(8080))
	}
	logs, total, _ := e.st.QueryAudit(context.Background(), store.AuditFilter{Action: "op"})
	if total != 3 || logs[0].OK || logs[0].Actor != "client:"+hubtest.MAC("10.0.0.5") {
		t.Fatalf("op audit (incl. rejected): %+v", logs)
	}
}

func TestDuplicateOpReacked(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	a.Send("op", pgctlOp(126, 42, addWL)) // seq 126 was the snapshot
	var ack OpAck
	mustMsg(t)(a.Expect("op_ack", wait)).Decode(&ack)
	if ack.AckedSeq != 126 || ack.Revision != 42 || !ack.Results[0].Accepted {
		t.Fatalf("duplicate: %+v", ack)
	}
	if _, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatal("duplicate op must not trigger sync")
	}
}

func TestLiveOps(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	// in-order op: no sync needed
	a.Send("op", pgctlOp(127, 42, addWL))
	var ack OpAck
	mustMsg(t)(a.Expect("op_ack", wait)).Decode(&ack)
	if ack.Revision != 43 || !ack.Results[0].Accepted {
		t.Fatalf("%+v", ack)
	}
	if m, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatalf("unexpected %s", m.Type)
	}
	c, _ := e.st.ClientByIP(context.Background(), "10.0.0.5")
	if c.Revision != 43 || c.AppliedRevision != 43 {
		t.Fatalf("live op should leave client in sync: %+v", c)
	}
	// interleaved op (base_revision behind): sync follows
	a.Send("op", pgctlOp(128, 42, `{"cmd":"set_mode","port":9000,"mode":"allow","force":false,"keep_established":false}`))
	mustMsg(t)(a.Expect("op_ack", wait)).Decode(&ack)
	if ack.Revision != 44 {
		t.Fatalf("%+v", ack)
	}
	e.syncOK(a, 44)
	// reload op replaces policy
	a.Send("op", map[string]any{"seq": 129, "at": "2026-12-09T09:00:00Z", "source": "reload", "user": nil,
		"base_revision": 44, "policy": rawJSON(`{"default_mode":"monitor","ports":[]}`)})
	mustMsg(t)(a.Expect("op_ack", wait)).Decode(&ack)
	c, _ = e.st.ClientByIP(context.Background(), "10.0.0.5")
	if ack.Revision != 45 || string(c.Policy) != `{"default_mode":"monitor","ports":[]}` {
		t.Fatalf("reload: %+v %s", ack, c.Policy)
	}
}

func TestSnapshotNeverArrivedRetries(t *testing.T) {
	e := newEnv(t)
	a := e.dial()
	a.Send("hello", hello("10.0.0.7", "m1", 0, 3))
	e.approveNext(a)
	mustMsg(t)(a.Expect("welcome", wait))
	a.Close()
	c, err := e.st.ClientByIP(context.Background(), "10.0.0.7")
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return !e.hub.Online(c.ID) })
	b := e.dial()
	b.Send("hello", hello("10.0.0.7", "m1", 0, 4))
	var wel Welcome
	mustMsg(t)(b.Expect("welcome", wait)).Decode(&wel)
	if !wel.SnapshotRequired || wel.AckedSeq != 4 || wel.ClientID != c.ID {
		t.Fatalf("must ask for snapshot again: %+v", wel)
	}
}

func TestSyncFailureRecorded(t *testing.T) {
	e := newEnv(t)
	a := e.join("10.0.0.5", "m1")
	a.Close()
	b := e.dial()
	b.Send("hello", hello("10.0.0.5", "m1", 42, 126))
	mustMsg(t)(b.Expect("welcome", wait))
	m := mustMsg(t)(b.Expect("sync", wait))
	b.SendReply("sync_result", "r", m.ID, map[string]any{"ok": false, "revision": 41,
		"error": map[string]string{"code": "internal", "message": "nft failed"}})
	eventually(t, func() bool {
		c, _ := e.st.ClientByIP(context.Background(), "10.0.0.5")
		return c.SyncError == "internal: nft failed" && c.AppliedRevision == 41
	})
}
