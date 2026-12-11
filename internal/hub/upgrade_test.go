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
	m := mustMsg(t)(a.Expect("upgrade", wait))
	var um UpgradeMsg
	if err := m.Decode(&um); err != nil {
		t.Fatal(err)
	}
	if um.UpgradeID != up.ID || um.Version != "1.0.0" || um.Arch != "amd64" || um.SHA256 != pkg.SHA256 {
		t.Errorf("upgrade msg mismatch: %+v", um)
	}
	if !strings.HasPrefix(um.URL, "http://") || !strings.Contains(um.URL, "/download/upgrade/") {
		t.Errorf("download url: %s", um.URL)
	}
	raw := um.URL[strings.LastIndex(um.URL, "/")+1:]
	if b, err := base64.RawURLEncoding.DecodeString(raw); err != nil || len(b) != 32 {
		t.Errorf("token should be 32 bytes base64url, got %q", raw)
	}

	a.SendReply("upgrade_result", m.ID, m.ID, map[string]any{"ok": true, "upgrade_id": up.ID, "stage": "restarting"})
	eventuallyStatus(t, e, up.ID, store.UpgradeRestarting)
	row, err := e.st.ClientByID(context.Background(), id)
	if err != nil || row.AgentVersion != "0.3.0" {
		t.Fatalf("version changed before hello confirm: %+v %v", row, err)
	}
}

func TestHubUpgradeHelloConfirmsSuccess(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.join("10.0.0.1", "mac-001")
	id := e.clientID("10.0.0.1")
	up, err := e.hub.Upgrade(context.Background(), id, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m := mustMsg(t)(a.Expect("upgrade", wait))
	a.SendReply("upgrade_result", m.ID, m.ID, map[string]any{"ok": true, "upgrade_id": up.ID, "stage": "restarting"})
	eventuallyStatus(t, e, up.ID, store.UpgradeRestarting)

	a.Close()
	eventually(t, func() bool { return !e.hub.Online(id) })
	b := e.dial()
	h := hello("10.0.0.1", "mac-001", 42, 126)
	h["agent_version"] = "1.0.0"
	h["last_upgrade"] = map[string]any{"upgrade_id": up.ID, "from_version": "0.3.0", "to_version": "1.0.0"}
	b.Send("hello", h)
	mustMsg(t)(b.Expect("welcome", wait))
	eventuallyStatus(t, e, up.ID, store.UpgradeSucceeded)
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
	mustMsg(t)(a.Expect("upgrade", wait))
	b.Close()
	eventually(t, func() bool { return !e.hub.Online(e.clientID("10.0.0.2")) })
	c := e.dial()
	h := hello("10.0.0.2", "mac-002", 42, 126)
	h["agent_version"] = "1.0.0"
	h["last_upgrade"] = map[string]any{"upgrade_id": up.ID, "from_version": "0.3.0", "to_version": "1.0.0"}
	c.Send("hello", h)
	mustMsg(t)(c.Expect("welcome", wait))
	upt, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || upt.Status != store.UpgradeSent {
		t.Fatalf("other client's hello changed upgrade: %+v %v", upt, err)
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
	m := mustMsg(t)(a.Expect("upgrade", wait))
	a.SendReply("upgrade_result", m.ID, m.ID, map[string]any{
		"ok": false, "upgrade_id": up.ID, "stage": "download",
		"error": map[string]any{"code": "checksum_mismatch", "message": "bad hash"},
	})
	eventuallyStatus(t, e, up.ID, store.UpgradeFailed)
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
	got := mustMsg(t)(a.Expect("upgrade", wait))
	var um UpgradeMsg
	got.Decode(&um)
	if um.UpgradeID != up.ID {
		t.Errorf("upgrade msg mismatch: %+v", um)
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
	got := mustMsg(t)(b.Expect("upgrade", wait))
	var um UpgradeMsg
	got.Decode(&um)
	if um.UpgradeID != up.ID {
		t.Errorf("upgrade id %s", um.UpgradeID)
	}
}

func TestHubUpgradeNoReplyStaysSent(t *testing.T) {
	opts := DefaultOptions(60)
	opts.ReplyTimeout = 100 * time.Millisecond
	e := newEnv(t, func(o *Options) { *o = opts })
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	e.join("10.0.0.1", "mac-001")
	up, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	eventuallyStatus(t, e, up.ID, store.UpgradeSent)
	time.Sleep(200 * time.Millisecond)
	upt, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || upt.Status != store.UpgradeSent {
		t.Fatalf("timeout should leave sent, got %+v %v", upt, err)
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
	mustMsg(t)(a.Expect("upgrade", wait))
	a.Send("event", map[string]any{"event": "shutdown", "reason": "upgrade"})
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
	mustMsg(t)(a.Expect("upgrade", wait))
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
	m := mustMsg(t)(a.Expect("upgrade", wait))
	var um UpgradeMsg
	m.Decode(&um)
	if !strings.HasPrefix(um.URL, "https://") {
		t.Fatalf("url %s", um.URL)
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
	up, err := e.hub.ForceUpgrade(context.Background(), id, pkg.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	m := mustMsg(t)(a.Expect("upgrade", wait))
	var um UpgradeMsg
	if err := m.Decode(&um); err != nil {
		t.Fatal(err)
	}
	if um.UpgradeID != up.ID || um.Arch != "amd64" || um.Version != "1.0.0" || !up.Forced {
		t.Fatalf("upgrade: %+v msg %+v", up, um)
	}
	row, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || !row.Forced || row.Status != store.UpgradeSent {
		t.Fatalf("stored %+v %v", row, err)
	}
	logs, _, err := e.st.QueryAudit(context.Background(), store.AuditFilter{Action: "upgrade_request", ClientID: id})
	if err != nil || len(logs) != 1 || !strings.Contains(string(logs[0].Detail), `"force":"true"`) {
		t.Fatalf("audit %+v %v", logs, err)
	}
}

func TestHubForceUpgradeDispatchesAfterSync(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "1.0.0", "amd64")
	a := e.dial()
	h := hello("10.0.0.1", "mac-001", 41, 125)
	delete(h, "arch")
	h["capabilities"] = map[string]any{"sampling": true}
	a.Send("hello", h)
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
	got := mustMsg(t)(a.Expect("upgrade", wait))
	var um UpgradeMsg
	got.Decode(&um)
	if um.UpgradeID != up.ID || um.Arch != "amd64" {
		t.Fatalf("dispatched %+v", um)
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
	m := mustMsg(t)(a.Expect("upgrade", wait))
	var um UpgradeMsg
	m.Decode(&um)
	if um.UpgradeID != up.ID || um.Version != "0.3.0" {
		t.Fatalf("msg %+v", um)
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
	m := mustMsg(t)(a.Expect("upgrade", wait))
	a.SendReply("error", "e-1", m.ID, map[string]any{"error": map[string]any{"code": "unknown_type", "message": "unknown"}})
	eventuallyStatus(t, e, up.ID, store.UpgradeFailed)
	row, err := e.st.UpgradeByID(context.Background(), up.ID)
	if err != nil || row.Error != "client does not recognize upgrade" {
		t.Fatalf("stored %+v %v", row, err)
	}
}
