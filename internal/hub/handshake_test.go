package hub

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wjzhangq/portguards/internal/hub/hubtest"
	"github.com/wjzhangq/portguards/internal/store"
)

func TestFirstJoinStoresSnapshot(t *testing.T) {
	e := newEnv(t)
	e.join("10.0.0.5", "m1")
	var c *store.Client
	eventually(t, func() bool {
		c, _ = e.st.ClientByIP(context.Background(), "10.0.0.5")
		return c != nil && c.AppliedRevision == 42
	})
	if !c.HasPolicy || c.Revision != 42 || c.AckedSeq != 126 || c.MachineID != "m1" || c.Hostname != "web-01" ||
		c.MAC != hubtest.MAC("10.0.0.5") || c.Approval != store.ApprovalApproved || c.ApprovedBy != "admin" {
		t.Fatalf("client row: %+v", c)
	}
	if !e.hub.Online(c.ID) {
		t.Fatal("should be online")
	}
}

func TestHelloErrors(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.HelloTimeout = 200 * time.Millisecond })
	a := e.dial()
	if code, _ := a.Closed(wait); code != CloseHelloTimeout {
		t.Fatalf("hello timeout: %d", code)
	}
	a = e.dial()
	h := hello("", "m1", 0, 0)
	delete(h, "client_ip")
	a.Send("hello", h)
	if code, _ := a.Closed(wait); code != CloseHelloTimeout {
		t.Fatalf("missing client_ip: %d", code)
	}
	for _, bad := range []map[string]any{{"mac": ""}, {"mac": "not-a-mac"}, {"mac": "00:11:22:33:44:55:66:77"}, {"hostname": ""}} {
		a = e.dial()
		h = hello("10.0.0.5", "m1", 0, 0)
		for k, v := range bad {
			h[k] = v
		}
		a.Send("hello", h)
		if code, _ := a.Closed(wait); code != CloseHelloTimeout {
			t.Fatalf("%v: %d", bad, code)
		}
	}
	a = e.dial()
	h = hello("10.0.0.5", "m1", 0, 0)
	h["protocol"] = 2
	a.Send("hello", h)
	m := mustMsg(t)(a.Expect("error", wait))
	var body struct{ Error ErrorObj }
	m.Decode(&body)
	if body.Error.Code != "unsupported_protocol" || len(body.Error.Supported) != 1 {
		t.Fatalf("error body: %s", m.Data)
	}
	if code, _ := a.Closed(wait); code != CloseUnsupported {
		t.Fatalf("protocol: %d", code)
	}
}

func TestBinaryFrameRejected(t *testing.T) {
	e := newEnv(t)
	a := e.dial()
	a.WS.Write(context.Background(), websocket.MessageBinary, []byte{1, 2})
	if code, _ := a.Closed(wait); code != websocket.StatusUnsupportedData {
		t.Fatalf("binary: %d", code)
	}
}

func TestHeartbeatTimeout(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.IdleTimeout = 300 * time.Millisecond; o.PingInterval = time.Hour })
	a := e.join("10.0.0.5", "m1")
	// the fake agent answers pings only if the server sends them; with a huge
	// ping interval and no traffic the server must give up.
	if code, _ := a.Closed(wait); code != CloseHeartbeat {
		t.Fatalf("heartbeat: %d", code)
	}
}

func TestPingKeepsAlive(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.IdleTimeout = 400 * time.Millisecond; o.PingInterval = 100 * time.Millisecond })
	a := e.join("10.0.0.5", "m1")
	if _, err := a.Closed(time.Second); err == nil {
		t.Fatal("pong replies must keep the connection alive")
	}
}
