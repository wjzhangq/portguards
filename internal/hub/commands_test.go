package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/policy"
)

func (e *env) joinWith(ip string, mutate func(map[string]any)) *hubtest.Agent {
	e.t.Helper()
	a := e.dial()
	body := hello(ip, "m-"+ip, 41, 125)
	if mutate != nil {
		mutate(body)
	}
	a.Send("hello", body)
	e.approveNext(a)
	mustMsg(e.t)(a.Expect("welcome", wait))
	a.Send("op", map[string]any{"seq": 126, "at": "2026-12-09T08:00:00Z", "source": "snapshot", "user": nil,
		"base_revision": 41, "policy": rawJSON(localPolicy)})
	mustMsg(e.t)(a.Expect("op_ack", wait))
	e.syncOK(a, 42)
	id := e.clientID(ip)
	eventually(e.t, func() bool {
		c := e.hub.conn(id)
		return c != nil && c.Ready()
	})
	return a
}

func TestHelloCommandsStoredThenCleared(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.5", func(h map[string]any) {
		h["commands"] = []string{"list", "proc_find"}
	})
	c, err := e.st.ClientByIP(context.Background(), "10.0.0.5")
	if err != nil || !SupportsCommand(c.Commands, "proc_find") || SupportsCommand(c.Commands, "set_mode") {
		t.Fatalf("stored commands: %s %v", c.Commands, err)
	}
	a.Close()
	eventually(t, func() bool { return !e.hub.Online(c.ID) })
	b := e.dial()
	b.Send("hello", hello("10.0.0.5", "m-10.0.0.5", 42, 126))
	mustMsg(t)(b.Expect("welcome", wait))
	c, _ = e.st.ClientByIP(context.Background(), "10.0.0.5")
	if len(c.Commands) != 0 || !SupportsCommand(c.Commands, "list_add") || SupportsCommand(c.Commands, "proc_find") {
		t.Fatalf("commands not cleared: %s", c.Commands)
	}
}

func TestCmdNotSentWhenOmitted(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.5", func(h map[string]any) {
		h["commands"] = []string{"list", "stats", "upgrade"}
	})
	id := e.clientID("10.0.0.5")
	r := recvDo(t, e.doAsync(id, cmdAdd))
	if !errors.Is(r.err, ErrUnsupportedCommand) {
		t.Fatalf("%v", r.err)
	}
	c, _ := e.st.ClientByID(context.Background(), id)
	if c.Revision != 42 {
		t.Fatalf("revision changed: %d", c.Revision)
	}
	if _, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatal("command was sent")
	}
}

func TestEmptyCommandsAcceptsNothing(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.5", func(h map[string]any) {
		h["commands"] = []string{}
	})
	id := e.clientID("10.0.0.5")
	r := recvDo(t, e.doAsync(id, `{"cmd":"samples","args":{"port":9000}}`))
	if !errors.Is(r.err, ErrUnsupportedCommand) {
		t.Fatalf("%v", r.err)
	}
	if _, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatal("command was sent")
	}
}

func TestUpgradeSkippedWhenCommandOmitted(t *testing.T) {
	e := newEnv(t)
	pkg := createPackage(t, e.st, "0.4.0", "amd64")
	a := e.joinWith("10.0.0.1", func(h map[string]any) {
		h["commands"] = []string{"list"}
	})
	_, err := e.hub.Upgrade(context.Background(), e.clientID("10.0.0.1"), pkg.ID, "admin")
	if !errors.Is(err, ErrUpgradeUnsupported) {
		t.Fatalf("%v", err)
	}
	if _, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatal("upgrade was sent")
	}
}

func TestFindProcsRejectsBadName(t *testing.T) {
	e := newEnv(t)
	a := e.joinWith("10.0.0.5", func(h map[string]any) {
		h["commands"] = []string{"proc_find"}
	})
	cases := [][]string{nil, {"a/b"}, {"bad\x00"}, {""}, {string(make([]byte, 65))}}
	for _, names := range cases {
		_, err := e.hub.FindProcsAll(context.Background(), "bob", names)
		if !policy.IsCode(err, policy.CodeInvalidArgument) {
			t.Fatalf("%q: %v", names, err)
		}
	}
	if _, err := a.Recv(200 * time.Millisecond); err == nil {
		t.Fatal("command was sent")
	}
}
