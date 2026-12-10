package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/coder/websocket"
	"github.com/wjzhangq/portguards/internal/store"
)

// run drives the whole session on the HTTP handler goroutine.
func (c *Conn) run() {
	defer c.cancel()
	if !c.readHello() {
		return
	}
	c.h.register(c)
	defer c.h.unregister(c)
	row, err := c.h.admit(c)
	if err != nil {
		slog.Error("admit client failed", "mac", c.hello.MAC, "err", err)
		c.closeWith(websocket.StatusInternalError, "internal error")
		return
	}
	if row.Approval == store.ApprovalRejected {
		c.reject(c.helloID)
		<-c.ctx.Done()
		return
	}
	go c.readLoop()
	go c.heartbeat()
	if row.Approval != store.ApprovalApproved && !c.awaitApproval() {
		return
	}
	st, err := c.h.attach(c)
	if errors.Is(err, errNotApproved) {
		<-c.ctx.Done()
		return
	} else if err != nil {
		slog.Error("attach client failed", "mac", c.hello.MAC, "err", err)
		c.closeWith(websocket.StatusInternalError, "internal error")
		return
	}
	go c.syncLoop()
	c.worker(st)
}

// awaitApproval answers pending and then holds the connection until an admin
// decides. Business messages get not_approved. It reports whether approved.
func (c *Conn) awaitApproval() bool {
	if _, err := c.send("pending", c.helloID, Pending{ClientID: c.clientID, Status: store.ApprovalPending,
		Message: "waiting for administrator approval"}); err != nil {
		return false
	}
	for {
		select {
		case <-c.ctx.Done():
			return false
		case d := <-c.decision:
			if d == store.ApprovalApproved {
				return true
			}
			c.reject("")
			<-c.ctx.Done() // let the close handshake finish
			return false
		case env := <-c.work:
			c.queuedBytes.Add(-int64(len(env.Data)))
			if env.Type != "hello" {
				c.send("error", env.ID, map[string]any{"error": ErrorObj{Code: "not_approved",
					Message: "client is waiting for approval"}})
			}
		}
	}
}

// reject tells the client it was rejected and closes with 4011.
func (c *Conn) reject(replyTo string) {
	c.SetOfflineReason("rejected")
	c.send("error", replyTo, map[string]any{"error": ErrorObj{Code: "rejected",
		Message: "client was rejected by an administrator"}})
	c.closeWith(CloseRejected, "rejected")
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
	if reason := normalizeHello(&hl); reason != "" {
		c.closeWith(CloseHelloTimeout, reason)
		return false
	}
	c.hello = hl
	c.helloID = env.ID
	return true
}

// maxHostname bounds hello.hostname (RFC 1035 name length).
const maxHostname = 253

// normalizeHello validates the identity fields in place and returns why the
// hello is invalid, or "".
func normalizeHello(hl *Hello) string {
	mac, err := net.ParseMAC(hl.MAC)
	if err != nil || len(mac) != 6 {
		return "hello.mac missing or invalid"
	}
	hl.MAC = mac.String()
	if hl.Hostname == "" || len(hl.Hostname) > maxHostname {
		return "hello.hostname missing or invalid"
	}
	ip, err := netip.ParseAddr(hl.ClientIP)
	if err != nil || !ip.Is4() {
		return "hello.client_ip missing or invalid"
	}
	hl.ClientIP = ip.String()
	return ""
}

// register claims hello.mac for c; an existing connection of the same MAC
// (usually stale after a network switch) is replaced with 4003.
func (h *Hub) register(c *Conn) {
	h.mu.Lock()
	old := h.byMAC[c.hello.MAC]
	h.byMAC[c.hello.MAC] = c
	if old != nil && old.clientID != "" && h.byID[old.clientID] == old {
		delete(h.byID, old.clientID)
	}
	h.mu.Unlock()
	if old != nil {
		old.closeWith(CloseReplaced, "replaced by a newer connection")
	}
}

func (h *Hub) unregister(c *Conn) {
	h.mu.Lock()
	current := h.byMAC[c.hello.MAC] == c
	if current {
		delete(h.byMAC, c.hello.MAC)
		if c.clientID != "" {
			delete(h.byID, c.clientID)
		}
	}
	h.mu.Unlock()
	if current && c.clientID != "" {
		f := store.Fields{"last_seen_at": h.now()}
		if r := c.getOfflineReason(); r == "" {
			f["offline_reason"] = "disconnected"
		} else {
			f["offline_reason"] = r
		}
		err := h.st.UpdateClientFields(context.Background(), c.clientID, f)
		if err != nil && !errors.Is(err, store.ErrNotFound) { // row deleted during the session
			slog.Error("mark client offline failed", "client_id", c.clientID, "err", err)
		}
	}
	c.cancel()
}
