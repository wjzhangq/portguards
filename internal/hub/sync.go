package hub

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

// sync sends the full server policy and records the outcome.
func (h *Hub) sync(c *Conn) {
	unlock, err := h.lock(c.ctx, c.clientID)
	if err != nil {
		return
	}
	defer unlock()
	h.syncLocked(c)
}

// syncLocked requires the client lock.
func (h *Hub) syncLocked(c *Conn) {
	ctx := context.Background()
	row, err := h.st.ClientByID(ctx, c.clientID)
	if err != nil || !row.HasPolicy {
		return
	}
	p, err := policy.Parse(row.Policy)
	if err != nil {
		slog.Error("stored policy is invalid", "client_id", c.clientID, "err", err)
		return
	}
	// Expired blacklist rules would be dropped by the client anyway; prune them
	// here too so the stored policy does not grow forever.
	if len(policy.DropExpired(&p, h.now())) > 0 {
		pb, _ := json.Marshal(p)
		if err := h.st.UpdateClientFields(ctx, c.clientID, store.Fields{"policy": pb}); err != nil {
			slog.Error("store pruned policy failed", "client_id", c.clientID, "err", err)
		}
	}
	pb, _ := json.Marshal(p)
	reply, err := c.request("sync", SyncMsg{Revision: row.Revision, Policy: pb})
	f := store.Fields{}
	var res Result
	switch {
	case err != nil:
		c.ready.Store(false)
		f["sync_error"] = "sync: " + err.Error()
	case json.Unmarshal(reply.Data, &res) != nil:
		c.ready.Store(false)
		f["sync_error"] = "sync: malformed sync_result"
	case res.OK:
		c.ready.Store(true)
		f["sync_error"], f["applied_revision"] = "", res.Revision
		// Check if there's a queued upgrade for this client and dispatch it.
		go c.h.maybeDispatchUpgrade(c)
	default:
		c.ready.Store(false)
		f["sync_error"], f["applied_revision"] = errText(res.Error), res.Revision
	}
	c.stateMu.Lock()
	c.warnings = res.Warnings
	c.stateMu.Unlock()
	if err := h.st.UpdateClientFields(ctx, c.clientID, f); err != nil {
		slog.Error("store sync result failed", "client_id", c.clientID, "err", err)
	}
	if !res.OK {
		h.audit.Log(ctx, audit.Entry{Actor: audit.System, ClientID: c.clientID, Action: "sync",
			Detail: map[string]any{"revision": row.Revision, "error": f["sync_error"]}, OK: false})
	}
}

func errText(e *ErrorObj) string {
	if e == nil {
		return "unknown error"
	}
	return e.Code + ": " + e.Message
}
