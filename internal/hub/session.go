package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"time"

	"github.com/coder/websocket"
	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
)

var errConflict = errors.New("client_ip in use by another machine")

// run drives the whole session on the HTTP handler goroutine.
func (c *Conn) run() {
	defer c.cancel()
	if !c.readHello() {
		return
	}
	if err := c.h.register(c); err != nil {
		c.h.audit.Log(c.ctx, audit.Entry{Actor: audit.ClientActor(c.hello.ClientIP), Action: "ip_conflict",
			Detail: map[string]any{"machine_id": c.hello.MachineID, "remote": c.remote}, OK: false})
		c.closeWith(CloseIPConflict, "client_ip is used by another machine")
		<-c.ctx.Done()
		return
	}
	defer c.h.unregister(c)
	st, err := c.h.attach(c)
	if err != nil {
		slog.Error("attach client failed", "client_ip", c.hello.ClientIP, "err", err)
		c.closeWith(websocket.StatusInternalError, "internal error")
		return
	}
	go c.readLoop()
	go c.heartbeat()
	go c.syncLoop()
	c.worker(st)
}

// readHello waits for a valid hello; it closes the connection on failure.
func (c *Conn) readHello() bool {
	timer := time.AfterFunc(c.h.opts.HelloTimeout, func() { c.closeWith(CloseHelloTimeout, "hello timeout") })
	defer timer.Stop()
	env, err := c.read()
	if err != nil {
		return false
	}
	var hl Hello
	if env.Type != "hello" || json.Unmarshal(env.Data, &hl) != nil {
		c.closeWith(CloseHelloTimeout, "first message must be hello")
		return false
	}
	if hl.Protocol != ProtocolVersion {
		c.send("error", env.ID, map[string]any{"error": ErrorObj{Code: "unsupported_protocol",
			Message: "unsupported protocol version", Supported: []int{ProtocolVersion}}})
		c.closeWith(CloseUnsupported, "unsupported protocol")
		return false
	}
	ip, err := netip.ParseAddr(hl.ClientIP)
	if err != nil || !ip.Is4() {
		c.closeWith(CloseHelloTimeout, "hello.client_ip missing or invalid")
		return false
	}
	hl.ClientIP = ip.String()
	c.hello = hl
	c.helloID = env.ID
	return true
}

// register claims hello.client_ip for c, replacing a stale connection of the
// same machine (4003) or refusing a different machine (4010).
func (h *Hub) register(c *Conn) error {
	h.mu.Lock()
	old := h.byIP[c.hello.ClientIP]
	if old != nil && old.hello.MachineID != c.hello.MachineID {
		h.mu.Unlock()
		return errConflict
	}
	h.byIP[c.hello.ClientIP] = c
	if old != nil && old.clientID != "" && h.byID[old.clientID] == old {
		delete(h.byID, old.clientID)
	}
	h.mu.Unlock()
	if old != nil {
		old.closeWith(CloseReplaced, "replaced by a newer connection")
	}
	return nil
}

func (h *Hub) unregister(c *Conn) {
	h.mu.Lock()
	current := h.byIP[c.hello.ClientIP] == c
	if current {
		delete(h.byIP, c.hello.ClientIP)
		if c.clientID != "" {
			delete(h.byID, c.clientID)
		}
	}
	h.mu.Unlock()
	if current && c.clientID != "" {
		f := store.Fields{"last_seen_at": h.now()}
		if c.offlineReason == "" {
			f["offline_reason"] = "disconnected"
		}
		if err := h.st.UpdateClientFields(context.Background(), c.clientID, f); err != nil {
			slog.Error("mark client offline failed", "client_id", c.clientID, "err", err)
		}
	}
	c.cancel()
}
