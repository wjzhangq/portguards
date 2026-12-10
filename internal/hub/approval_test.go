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

// pendingAgent dials, says hello for a new MAC and returns the agent and
// the client id from pending.
func (e *env) pendingAgent(ip string) (*hubtest.Agent, string) {
	e.t.Helper()
	a := e.dial()
	hid := a.Send("hello", hello(ip, "m1", 41, 125))
	m := mustMsg(e.t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if m.ReplyTo != hid || p.Status != store.ApprovalPending {
		e.t.Fatalf("pending: %s reply_to=%s", m.Data, m.ReplyTo)
	}
	return a, p.ClientID
}

func errorCode(t *testing.T, m hubtest.Msg) string {
	t.Helper()
	var body struct{ Error ErrorObj }
	m.Decode(&body)
	return body.Error.Code
}

func TestPendingUntilApproved(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a, id := e.pendingAgent("10.0.0.5")
	c, _ := e.st.ClientByID(ctx, id)
	if c.Approval != store.ApprovalPending || c.HasPolicy || c.Hostname != "web-01" || c.ClientIP != "10.0.0.5" {
		t.Fatalf("pending row: %+v", c)
	}
	if !e.hub.Online(id) || len(e.hub.OnlineIDs()) != 0 {
		t.Fatal("pending client is online but not listed as an approved connection")
	}
	if _, err := e.hub.Do(ctx, id, "admin", policy.Request{Cmd: "list"}); !errors.Is(err, ErrOffline) {
		t.Fatalf("cmd to pending client: %v", err)
	}
	// business messages are refused while pending
	sid := a.Send("ssh_events", map[string]any{"events": []any{}})
	m := mustMsg(t)(a.Expect("error", wait))
	if m.ReplyTo != sid || errorCode(t, m) != "not_approved" {
		t.Fatalf("not_approved: %s", m.Data)
	}
	if _, err := e.hub.SetApproval(ctx, id, "admin", ActionRevoke); !errors.Is(err, ErrBadTransition) {
		t.Fatalf("revoke pending: %v", err)
	}
	if st, err := e.hub.SetApproval(ctx, id, "admin", ActionApprove); err != nil || st != store.ApprovalApproved {
		t.Fatalf("approve: %s %v", st, err)
	}
	w := mustMsg(t)(a.Expect("welcome", wait))
	var wel Welcome
	w.Decode(&wel)
	if wel.ClientID != id || !wel.SnapshotRequired {
		t.Fatalf("welcome after approval: %+v", wel)
	}
	if _, err := e.hub.SetApproval(ctx, id, "admin", ActionApprove); !errors.Is(err, ErrBadTransition) {
		t.Fatalf("approve twice: %v", err)
	}
}

func TestRejectWhilePending(t *testing.T) {
	e := newEnv(t)
	a, id := e.pendingAgent("10.0.0.5")
	if _, err := e.hub.SetApproval(context.Background(), id, "admin", ActionReject); err != nil {
		t.Fatal(err)
	}
	if m := mustMsg(t)(a.Expect("error", wait)); errorCode(t, m) != "rejected" {
		t.Fatalf("rejected: %s", m.Data)
	}
	if code, _ := a.Closed(wait); code != CloseRejected {
		t.Fatalf("close: %d", code)
	}
	// reconnecting is refused right away
	b := e.dial()
	hid := b.Send("hello", hello("10.0.0.5", "m1", 0, 0))
	m := mustMsg(t)(b.Expect("error", wait))
	if m.ReplyTo != hid || errorCode(t, m) != "rejected" {
		t.Fatalf("reconnect: %s", m.Data)
	}
	if code, _ := b.Closed(wait); code != CloseRejected {
		t.Fatalf("reconnect close: %d", code)
	}
	eventually(t, func() bool { c, _ := e.st.ClientByID(context.Background(), id); return c.OfflineReason == "rejected" })
}

func TestRejectAndRevokeLiveClient(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.join("10.0.0.5", "m1")
	c, _ := e.st.ClientByMAC(ctx, hubtest.MAC("10.0.0.5"))
	if _, err := e.hub.SetApproval(ctx, c.ID, "admin", ActionRevoke); err != nil {
		t.Fatal(err)
	}
	if code, _ := a.Closed(wait); code != CloseRevoked {
		t.Fatalf("revoke: %d", code)
	}
	// back to pending on reconnect; the policy is kept
	b := e.dial()
	b.Send("hello", hello("10.0.0.5", "m1", 42, 126))
	mustMsg(t)(b.Expect("pending", wait))
	if c, _ = e.st.ClientByID(ctx, c.ID); c.Approval != store.ApprovalPending || !c.HasPolicy || c.ApprovedBy != "" {
		t.Fatalf("after revoke: %+v", c)
	}
	e.hub.SetApproval(ctx, c.ID, "admin", ActionApprove)
	w := mustMsg(t)(b.Expect("welcome", wait))
	var wel Welcome
	w.Decode(&wel)
	if wel.SnapshotRequired {
		t.Fatal("re-approved client keeps its policy")
	}
	e.syncOK(b, 42)
	if _, err := e.hub.SetApproval(ctx, c.ID, "admin", ActionReject); err != nil {
		t.Fatal(err)
	}
	if m := mustMsg(t)(b.Expect("error", wait)); errorCode(t, m) != "rejected" {
		t.Fatalf("live reject: %s", m.Data)
	}
	if code, _ := b.Closed(wait); code != CloseRejected {
		t.Fatalf("live reject close: %d", code)
	}
}

func TestSameMACReplacesConnection(t *testing.T) {
	e := newEnv(t)
	old := e.join("10.0.0.5", "m1")
	newer := e.dial()
	newer.Send("hello", hello("10.0.0.5", "m1", 42, 126))
	mustMsg(t)(newer.Expect("welcome", wait))
	if code, _ := old.Closed(wait); code != CloseReplaced {
		t.Fatalf("replaced: %d", code)
	}
	e.syncOK(newer, 42)
}

func TestSameIPDifferentMACIsAnotherClient(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	old := e.join("10.0.0.5", "m1")
	h := hello("10.0.0.5", "m2", 0, 0)
	h["mac"] = "02:aa:bb:cc:dd:ee"
	b := e.dial()
	b.Send("hello", h)
	mustMsg(t)(b.Expect("pending", wait))
	if _, err := old.Closed(200 * time.Millisecond); err == nil {
		t.Fatal("another MAC must not replace the existing connection")
	}
	list, _ := e.st.ListClients(ctx)
	if len(list) != 2 {
		t.Fatalf("clients: %d", len(list))
	}
}

func TestIdentityChangeRaisesAlert(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.join("10.0.0.5", "m1").Close()
	c, _ := e.st.ClientByMAC(ctx, hubtest.MAC("10.0.0.5"))
	eventually(t, func() bool { return !e.hub.Online(c.ID) })
	b := e.dial()
	h := hello("10.0.0.5", "m2", 42, 126)
	h["hostname"] = "evil"
	b.Send("hello", h)
	mustMsg(t)(b.Expect("welcome", wait))
	c, _ = e.st.ClientByID(ctx, c.ID)
	if c.Alert == "" || c.MachineID != "m2" || c.Hostname != "evil" {
		t.Fatalf("identity alert: %+v", c)
	}
	logs, _, _ := e.st.QueryAudit(ctx, store.AuditFilter{Action: "identity_changed"})
	if len(logs) != 1 {
		t.Fatalf("identity audit: %+v", logs)
	}
}

func TestLegacyClientAdoptedByIP(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	legacy := &store.Client{ClientIP: "10.0.0.5", Approval: store.ApprovalApproved, HasPolicy: true, Revision: 42,
		AppliedRevision: 42, AckedSeq: 126, Policy: []byte(localPolicy)}
	if err := e.st.CreateClient(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	a := e.dial()
	a.Send("hello", hello("10.0.0.5", "m1", 42, 126))
	w := mustMsg(t)(a.Expect("welcome", wait))
	var wel Welcome
	w.Decode(&wel)
	if wel.ClientID != legacy.ID || wel.SnapshotRequired {
		t.Fatalf("legacy welcome: %+v", wel)
	}
	e.syncOK(a, 42)
	if c, _ := e.st.ClientByID(ctx, legacy.ID); c.MAC != hubtest.MAC("10.0.0.5") {
		t.Fatalf("mac not bound: %+v", c)
	}
}
