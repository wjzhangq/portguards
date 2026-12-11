package hub

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func TestHubUpgradeOnlineClient(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	id := e.clientID("10.0.0.1")

	up, err := e.hub.Upgrade(context.Background(), id, pkg.ID, "admin")
	if err != nil {
		t.Fatalf("upgrade failed: %v", err)
	}
	m, args := expectUpgradeCmd(t, a)
	if args.UpgradeID != up.ID || args.Version != "1.0.0" || args.Arch != "amd64" || args.SHA256 != pkg.SHA256 || args.Force {
		t.Errorf("upgrade args mismatch: %+v", args)
	}
	if !strings.HasPrefix(args.URL, "http://") || !strings.Contains(args.URL, "/download/upgrade/") {
		t.Errorf("download url: %s", args.URL)
	}
	raw := args.URL[strings.LastIndex(args.URL, "/")+1:]
	if b, err := base64.RawURLEncoding.DecodeString(raw); err != nil || len(b) != 32 {
		t.Errorf("token should be 32 bytes base64url, got %q", raw)
	}

	acceptUpgrade(a, m, up.ID)
	eventuallyStatus(t, e, up.ID, store.UpgradeAccepted)
	row, err := e.st.ClientByID(context.Background(), id)
	if err != nil || row.AgentVersion != "0.3.0" {
		t.Fatalf("version changed before upgrade_succeeded: %+v %v", row, err)
	}
}

func TestHubUpgradeSucceededEvent(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	id := e.clientID("10.0.0.1")
	up, err := e.hub.Upgrade(context.Background(), id, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := expectUpgradeCmd(t, a)
	acceptUpgrade(a, m, up.ID)
	eventuallyStatus(t, e, up.ID, store.UpgradeAccepted)
	a.Send("event", map[string]any{
		"event": "upgrade_succeeded", "upgrade_id": up.ID, "from": "0.3.0", "to": "1.0.0",
	})
	eventuallyStatus(t, e, up.ID, store.UpgradeSucceeded)
	if _, err := a.Recv(150 * time.Millisecond); err == nil {
		t.Fatal("server replied to event")
	}
}

func TestHubUpgradeHelloDoesNotConfirm(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	id := e.clientID("10.0.0.1")
	up, err := e.hub.Upgrade(context.Background(), id, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := expectUpgradeCmd(t, a)
	acceptUpgrade(a, m, up.ID)
	eventuallyStatus(t, e, up.ID, store.UpgradeAccepted)

	a.Close()
	eventually(t, func() bool { return !e.hub.Online(id) })
	b := e.dial()
	h := hello("10.0.0.1", "mac-001", 42, 126)
	h["agent_version"] = "1.0.0"
	h["last_upgrade"] = map[string]any{"upgrade_id": up.ID, "from_version": "0.3.0", "to_version": "1.0.0"}
	b.Send("hello", h)
	mustMsg(t)(b.Expect("welcome", wait))
	upt, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || upt.Status != store.UpgradeAccepted {
		t.Fatalf("hello changed upgrade: %+v %v", upt, err)
	}
}

func TestHubUpgradeHelloIgnoresOtherClient(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	b := e.join("10.0.0.2", "mac-002")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("cmd", wait))
	b.Close()
	eventually(t, func() bool { return !e.hub.Online(e.clientID("10.0.0.2")) })
	c := e.dial()
	h := hello("10.0.0.2", "mac-002", 42, 126)
	h["agent_version"] = "1.0.0"
	c.Send("hello", h)
	mustMsg(t)(c.Expect("welcome", wait))
	c.Send("event", map[string]any{"event": "upgrade_succeeded", "upgrade_id": up.ID, "from": "0.3.0", "to": "1.0.0"})
	time.Sleep(150 * time.Millisecond)
	upt, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || upt.Status != store.UpgradeSent {
		t.Fatalf("other client changed upgrade: %+v %v", upt, err)
	}
}

func TestHubUpgradeFailure(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := expectUpgradeCmd(t, a)
	a.SendReply("cmd_result", "r-"+m.ID, m.ID, map[string]any{
		"ok": false, "error": map[string]any{"code": "invalid_argument", "message": "bad version"},
	})
	eventuallyStatus(t, e, up.ID, store.UpgradeFailed)
	row, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || row.Error != "bad version" || row.Stage != "rejected" {
		t.Fatalf("stored %+v %v", row, err)
	}
}

func TestHubUpgradeNotReadyStaysQueued(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.dial()
	a.Send("hello", hello("10.0.0.1", "mac-001", 41, 125))
	m := mustMsg(t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if _, err := e.hub.SetApproval(context.Background(), p.ClientID, "admin", ActionApprove); err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("welcome", wait))

	up, err := e.hub.Upgrade(context.Background(), p.ClientID, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if up.Status != store.UpgradeQueued {
		t.Fatalf("expected queued, got %s", up.Status)
	}
	if _, err := a.Recv(150 * time.Millisecond); err == nil {
		t.Fatal("upgrade dispatched before sync")
	}
	a.Send("op", map[string]any{"seq": 126, "at": "2026-12-09T08:00:00Z", "source": "snapshot", "user": nil,
		"base_revision": 41, "policy": rawJSON(localPolicy)})
	mustMsg(t)(a.Expect("op_ack", wait))
	m = mustMsg(t)(a.Expect("sync", wait))
	var s SyncMsg
	m.Decode(&s)
	a.SendReply("sync_result", "r-"+m.ID, m.ID, map[string]any{"ok": true, "revision": s.Revision})
	_, args := expectUpgradeCmd(t, a)
	if args.UpgradeID != up.ID {
		t.Errorf("upgrade args mismatch: %+v", args)
	}
}

func TestHubUpgradeDisconnectedClient(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	id := e.clientID("10.0.0.1")
	a.Close()
	eventually(t, func() bool { return !e.hub.Online(id) })

	up, err := e.hub.Upgrade(context.Background(), id, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if up.Status != store.UpgradeQueued {
		t.Fatalf("expected queued, got %s", up.Status)
	}
	b := e.dial()
	b.Send("hello", hello("10.0.0.1", "mac-001", 42, 126))
	mustMsg(t)(b.Expect("welcome", wait))
	e.syncOK(b, 42)
	_, args := expectUpgradeCmd(t, b)
	if args.UpgradeID != up.ID {
		t.Errorf("upgrade id %s", args.UpgradeID)
	}
}

func TestHubUpgradeNoReplyFails(t *testing.T) {
	opts := DefaultOptions(60)
	opts.ReplyTimeout = 100 * time.Millisecond
	e := newEnv(t, func(o *Options) { *o = opts })
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	eventuallyStatus(t, e, up.ID, store.UpgradeFailed)
	upt, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || upt.Error != "client did not acknowledge upgrade" {
		t.Fatalf("timeout should fail the upgrade, got %+v %v", upt, err)
	}
}

func TestHubUpgradeShutdownMarksRestarting(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("cmd", wait))
	a.Send("event", map[string]any{"event": "shutdown", "reason": "upgrade", "upgrade_id": up.ID})
	eventuallyStatus(t, e, up.ID, store.UpgradeRestarting)
	if _, err := a.Recv(150 * time.Millisecond); err == nil {
		t.Fatal("server replied to event")
	}
}

func TestHubUpgradeSweeper(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	e.join("10.0.0.1", "mac-001")
	up := &store.Upgrade{
		ID: store.NewUpgradeID(), ClientID: e.clientID("10.0.0.1"), PackageID: pkg.ID,
		FromVersion: "0.2.0", ToVersion: "1.0.0", Status: store.UpgradeSent, Operator: "admin",
		CreatedAt: time.Now(), SentAt: time.Now().Add(-15 * time.Minute),
	}
	if err := e.st.CreateUpgrade(context.Background(), up); err != nil {
		t.Fatal(err)
	}
	got, err := e.hub.ExpireStaleUpgrades(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != up.ID || got[0].Status != store.UpgradeUnknown {
		t.Errorf("expected 1 unknown upgrade, got %+v", got)
	}
}

func TestHubUpgradeArchMismatch(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	dialAndJoinWithArch(t, e, "10.0.0.1", "mac-001", "arm64")
	_, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if !errors.Is(err, ErrArchMismatch) {
		t.Fatalf("expected arch mismatch, got %v", err)
	}
}

func TestHubUpgradeMissingArch(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.dial()
	h := hello("10.0.0.1", "mac-001", 41, 125)
	delete(h, "arch")
	a.Send("hello", h)
	m := mustMsg(t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if _, err := e.hub.SetApproval(context.Background(), p.ClientID, "admin", ActionApprove); err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("welcome", wait))
	a.Send("op", map[string]any{"seq": 126, "at": "2026-12-09T08:00:00Z", "source": "snapshot", "user": nil,
		"base_revision": 41, "policy": rawJSON(localPolicy)})
	mustMsg(t)(a.Expect("op_ack", wait))
	syncMsg := mustMsg(t)(a.Expect("sync", wait))
	var s SyncMsg
	syncMsg.Decode(&s)
	a.SendReply("sync_result", "r-"+syncMsg.ID, syncMsg.ID, map[string]any{"ok": true, "revision": s.Revision})
	eventually(t, func() bool { return e.hub.conn(p.ClientID).Ready() })
	_, err := e.hub.Upgrade(context.Background(), p.ClientID, pkg.ID, "admin")
	if !errors.Is(err, ErrUpgradeUnsupported) {
		t.Fatalf("expected unsupported, got %v", err)
	}
}

func TestHubUpgradeCancel(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.dial()
	a.Send("hello", hello("10.0.0.1", "mac-001", 41, 125))
	m := mustMsg(t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if _, err := e.hub.SetApproval(context.Background(), p.ClientID, "admin", ActionApprove); err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("welcome", wait))
	up, err := e.hub.Upgrade(context.Background(), p.ClientID, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.hub.CancelUpgrade(context.Background(), up.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	upt, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || upt.Status != store.UpgradeCanceled {
		t.Fatalf("expected canceled, got %+v %v", upt, err)
	}
	if err := e.hub.CancelUpgrade(context.Background(), up.ID, "admin"); !errors.Is(err, ErrNotCancelable) {
		t.Fatalf("expected ErrNotCancelable, got %v", err)
	}
}

func TestHubUpgradeSentNotCancelable(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("cmd", wait))
	eventuallyStatus(t, e, up.ID, store.UpgradeSent)
	if err := e.hub.CancelUpgrade(context.Background(), up.ID, "admin"); !errors.Is(err, ErrNotCancelable) {
		t.Fatalf("expected ErrNotCancelable, got %v", err)
	}
}

func TestHubUpgradeSameVersion(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "0.3.0", "amd64")
	e.join("10.0.0.1", "mac-001")
	_, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if !errors.Is(err, ErrSameVersion) {
		t.Fatalf("expected same version, got %v", err)
	}
}

func TestHubUpgradeUnsupported(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	dialAndJoinWithCaps(t, e, "10.0.0.1", "mac-001", map[string]any{"sampling": true})
	_, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if !errors.Is(err, ErrUpgradeUnsupported) {
		t.Fatalf("expected unsupported, got %v", err)
	}
}

func TestHubUpgradeExplicitlyDisabled(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	dialAndJoinWithCaps(t, e, "10.0.0.1", "mac-001", map[string]any{"upgrade": false})
	_, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if !errors.Is(err, ErrUpgradeUnsupported) {
		t.Fatalf("expected unsupported, got %v", err)
	}
}

func TestHubUpgradeActiveConstraint(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	p1 := approveOnly(t, e, "10.0.0.1", "mac-001")
	p2 := approveOnly(t, e, "10.0.0.2", "mac-002")
	up1, err := e.hub.Upgrade(context.Background(), p1, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	pkg2 := createPackage(t, e.st, "1.1.0", "amd64")
	if _, err := e.hub.Upgrade(context.Background(), p2, pkg2.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.hub.Upgrade(context.Background(), p1, pkg.ID, "admin"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if err := e.hub.CancelUpgrade(context.Background(), up1.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.hub.Upgrade(context.Background(), p1, pkg.ID, "admin"); err != nil {
		t.Fatal(err)
	}
}

func TestHubUpgradeHTTPSURL(t *testing.T) {
	e := newEnv(t, func(o *Options) {
		o.IsHTTPS = func(*http.Request) bool { return true }
	})
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	if _, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	_, args := expectUpgradeCmd(t, a)
	if !strings.HasPrefix(args.URL, "https://") {
		t.Fatalf("url %s", args.URL)
	}
}

func TestHubUpgradePackageAndClientErrors(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	e.join("10.0.0.1", "mac-001")
	_, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), 99999, "admin")
	if !errors.Is(err, ErrPackageNotFound) {
		t.Fatalf("package: %v", err)
	}
	_, err = e.hub.Upgrade(context.Background(), "agt_missing", pkg.ID, "admin")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("client: %v", err)
	}
}

func eventuallyStatus(t *testing.T, e *env, id, status string) {
	t.Helper()
	eventually(t, func() bool {
		upt, err := e.st.UpgradeByID(context.Background(), id)
		return err == nil && upt.Status == status
	})
}

func approveOnly(t *testing.T, e *env, ip, machine string) string {
	t.Helper()
	a := e.dial()
	a.Send("hello", hello(ip, machine, 41, 125))
	m := mustMsg(t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if _, err := e.hub.SetApproval(context.Background(), p.ClientID, "admin", ActionApprove); err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("welcome", wait))
	return p.ClientID
}

func createPackage(t *testing.T, st *store.Store, version, arch string) *store.UpgradePackage {
	t.Helper()
	pkg := &store.UpgradePackage{Version: version, Arch: arch, SHA256: "abc123", Size: 1024, UploadedBy: "admin"}
	if err := st.CreatePackage(context.Background(), pkg); err != nil {
		t.Fatal(err)
	}
	return pkg
}

func dialAndJoinWithArch(t *testing.T, e *env, ip, machine, arch string) *hubtest.Agent {
	t.Helper()
	return dialReady(t, e, ip, machine, arch, map[string]any{"sampling": true, "rule_hits": true, "upgrade": true})
}

func dialAndJoinWithCaps(t *testing.T, e *env, ip, machine string, caps map[string]any) *hubtest.Agent {
	t.Helper()
	return dialReady(t, e, ip, machine, "amd64", caps)
}

func dialReady(t *testing.T, e *env, ip, machine, arch string, caps map[string]any) *hubtest.Agent {
	t.Helper()
	a := e.dial()
	h := hello(ip, machine, 41, 125)
	h["capabilities"] = caps
	if arch == "" {
		delete(h, "arch")
	} else {
		h["arch"] = arch
	}
	a.Send("hello", h)
	m := mustMsg(t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if _, err := e.hub.SetApproval(context.Background(), p.ClientID, "admin", ActionApprove); err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("welcome", wait))
	a.Send("op", map[string]any{"seq": 126, "at": "2026-12-09T08:00:00Z", "source": "snapshot", "user": nil,
		"base_revision": 41, "policy": rawJSON(localPolicy)})
	mustMsg(t)(a.Expect("op_ack", wait))
	syncMsg := mustMsg(t)(a.Expect("sync", wait))
	var s SyncMsg
	syncMsg.Decode(&s)
	a.SendReply("sync_result", "r-"+syncMsg.ID, syncMsg.ID, map[string]any{"ok": true, "revision": s.Revision})
	eventually(t, func() bool {
		c := e.hub.conn(p.ClientID)
		return c != nil && c.Ready()
	})
	return a
}

func TestHubForceUpgradeMissingArch(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := dialReady(t, e, "10.0.0.1", "mac-001", "", map[string]any{"sampling": true})
	id := e.clientID("10.0.0.1")
	if _, err := e.hub.Upgrade(context.Background(), id, pkg.ID, "admin"); !errors.Is(err, ErrUpgradeUnsupported) {
		t.Fatalf("expected unsupported, got %v", err)
	}
	if _, err := e.hub.ForceUpgrade(context.Background(), id, pkg.ID, "admin"); !errors.Is(err, ErrUpgradeUnsupported) {
		t.Fatalf("force without arch: %v", err)
	}
	if _, err := a.Recv(150 * time.Millisecond); err == nil {
		t.Fatal("force dispatched without upgrade support")
	}
}

func TestHubForceUpgradeDispatchesAfterSync(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "0.3.0", "amd64")
	a := e.dial()
	a.Send("hello", hello("10.0.0.1", "mac-001", 41, 125))
	m := mustMsg(t)(a.Expect("pending", wait))
	var p Pending
	m.Decode(&p)
	if _, err := e.hub.SetApproval(context.Background(), p.ClientID, "admin", ActionApprove); err != nil {
		t.Fatal(err)
	}
	mustMsg(t)(a.Expect("welcome", wait))
	up, err := e.hub.ForceUpgrade(context.Background(), p.ClientID, pkg.ID, "admin")
	if err != nil || up.Status != store.UpgradeQueued || !up.Forced {
		t.Fatalf("queue: %+v %v", up, err)
	}
	if _, err := a.Recv(150 * time.Millisecond); err == nil {
		t.Fatal("upgrade dispatched before sync")
	}
	a.Send("op", map[string]any{"seq": 126, "at": "2026-12-09T08:00:00Z", "source": "snapshot", "user": nil,
		"base_revision": 41, "policy": rawJSON(localPolicy)})
	mustMsg(t)(a.Expect("op_ack", wait))
	m = mustMsg(t)(a.Expect("sync", wait))
	var s SyncMsg
	m.Decode(&s)
	a.SendReply("sync_result", "r-"+m.ID, m.ID, map[string]any{"ok": true, "revision": s.Revision})
	_, args := expectUpgradeCmd(t, a)
	if args.UpgradeID != up.ID || args.Version != "0.3.0" || !args.Force {
		t.Fatalf("dispatched %+v", args)
	}
}

func TestHubForceUpgradeSameVersion(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "0.3.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	id := e.clientID("10.0.0.1")
	if _, err := e.hub.Upgrade(context.Background(), id, pkg.ID, "admin"); !errors.Is(err, ErrSameVersion) {
		t.Fatalf("expected same version, got %v", err)
	}
	up, err := e.hub.ForceUpgrade(context.Background(), id, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	_, args := expectUpgradeCmd(t, a)
	if args.UpgradeID != up.ID || args.Version != "0.3.0" || !args.Force {
		t.Fatalf("args %+v", args)
	}
}

func TestHubUpgradeUnknownTypeFails(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := expectUpgradeCmd(t, a)
	a.SendReply("error", "e-1", m.ID, map[string]any{"error": map[string]any{"code": "unknown_type", "message": "unknown"}})
	eventuallyStatus(t, e, up.ID, store.UpgradeFailed)
	row, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || row.Error != "client does not recognize upgrade" {
		t.Fatalf("stored %+v %v", row, err)
	}
}

func TestHubUpgradeUnknownCommandFails(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := expectUpgradeCmd(t, a)
	a.SendReply("cmd_result", "r-"+m.ID, m.ID, map[string]any{
		"ok": false, "error": map[string]any{"code": "unknown_command", "message": "unknown command"},
	})
	eventuallyStatus(t, e, up.ID, store.UpgradeFailed)
	row, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || row.Error != "client does not recognize upgrade" {
		t.Fatalf("stored %+v %v", row, err)
	}
}

func TestHubUpgradeProgressAndFailure(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := expectUpgradeCmd(t, a)
	acceptUpgrade(a, m, up.ID)
	eventuallyStatus(t, e, up.ID, store.UpgradeAccepted)
	a.Send("event", map[string]any{
		"event": "upgrade_progress", "upgrade_id": up.ID, "stage": "download", "bytes": 10, "total": 20,
	})
	eventually(t, func() bool {
		upt, err := e.st.UpgradeByID(context.Background(), up.ID)
		return err == nil && upt.Status == store.UpgradeAccepted && upt.Stage == "download"
	})
	a.Send("event", map[string]any{
		"event": "upgrade_failed", "upgrade_id": up.ID, "stage": "verify", "error": "sha256 mismatch",
	})
	eventually(t, func() bool {
		upt, err := e.st.UpgradeByID(context.Background(), up.ID)
		return err == nil && upt.Status == store.UpgradeFailed && upt.Stage == "verify" && upt.Error == "sha256 mismatch"
	})
}

func TestHubUpgradeRolledBack(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := expectUpgradeCmd(t, a)
	acceptUpgrade(a, m, up.ID)
	eventuallyStatus(t, e, up.ID, store.UpgradeAccepted)
	a.Send("event", map[string]any{
		"event": "upgrade_rolled_back", "upgrade_id": up.ID, "stage": "start", "error": "upgrade did not complete",
	})
	eventually(t, func() bool {
		upt, err := e.st.UpgradeByID(context.Background(), up.ID)
		return err == nil && upt.Status == store.UpgradeFailed && upt.Stage == "start" && upt.Error == "upgrade did not complete"
	})
}

func TestHubUpgradeLateSuccessFromUnknown(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	id := e.clientID("10.0.0.1")
	up := &store.Upgrade{
		ID: store.NewUpgradeID(), ClientID: id, PackageID: pkg.ID,
		FromVersion: "0.3.0", ToVersion: "1.0.0", Status: store.UpgradeUnknown, Operator: "admin",
		CreatedAt: time.Now(),
	}
	if err := e.st.CreateUpgrade(context.Background(), up); err != nil {
		t.Fatal(err)
	}
	a.Send("event", map[string]any{"event": "upgrade_succeeded", "upgrade_id": up.ID, "from": "0.3.0", "to": "1.0.0"})
	eventuallyStatus(t, e, up.ID, store.UpgradeSucceeded)
}

func expectUpgradeCmd(t *testing.T, a *hubtest.Agent) (hubtest.Msg, upgradeArgs) {
	t.Helper()
	m := mustMsg(t)(a.Expect("cmd", wait))
	var msg upgradeCmd
	if err := m.Decode(&msg); err != nil {
		t.Fatal(err)
	}
	if msg.Cmd != "upgrade" {
		t.Fatalf("cmd %s", msg.Cmd)
	}
	return m, msg.Args
}

func acceptUpgrade(a *hubtest.Agent, m hubtest.Msg, id string) {
	a.SendReply("cmd_result", "r-"+m.ID, m.ID, map[string]any{
		"ok": true, "result": map[string]any{"state": "accepted", "upgrade_id": id},
	})
}
