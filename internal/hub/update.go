package hub

import (
	"context"
	"encoding/json"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

// UpdatePolicy edits the client policy with fn (used for client-level
// settings and internal rule removals), bumps the revision and pushes it
// with a sync when the client is online.
func (h *Hub) UpdatePolicy(ctx context.Context, clientID, operator string, fn func(*policy.Policy) error) (Outcome, error) {
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	row, err := h.st.ClientByID(ctx, clientID)
	if err != nil {
		return Outcome{}, err
	}
	if !row.HasPolicy {
		return Outcome{}, ErrNoPolicy
	}
	before, err := policy.Parse(row.Policy)
	if err != nil {
		return Outcome{}, err
	}
	next := before.Clone()
	if err := fn(&next); err != nil {
		return Outcome{}, err
	}
	if err := policy.Validate(next, ClientCtx(row)); err != nil {
		return Outcome{}, err
	}
	pb, _ := json.Marshal(next)
	rev := row.Revision + 1
	if err := h.st.UpdateClientFields(ctx, clientID, store.Fields{"policy": pb, "revision": rev}); err != nil {
		return Outcome{}, err
	}
	h.audit.Log(ctx, audit.Entry{Actor: operator, ClientID: clientID, Action: "policy_update",
		Detail: map[string]any{"revision": rev, "default_mode": next.DefaultMode, "gateway_macs": next.GatewayMACs,
			"sample": next.Sample}, OK: true})
	if h.OnPolicyChanged != nil {
		h.OnPolicyChanged(clientID, before, next)
	}
	out := Outcome{Revision: rev, Offline: true, Result: Result{OK: true, Revision: rev}}
	if c := h.conn(clientID); c != nil {
		h.syncLocked(c)
		if fresh, err := h.st.ClientByID(ctx, clientID); err == nil {
			out.Offline = fresh.AppliedRevision != rev
			if fresh.SyncError != "" {
				out.Result = Result{OK: false, Revision: fresh.AppliedRevision, Error: &ErrorObj{Code: "sync_failed", Message: fresh.SyncError}}
			}
		}
	}
	return out, nil
}

// RequestSync pushes the stored policy to a live client.
func (h *Hub) RequestSync(clientID string) {
	if c := h.conn(clientID); c != nil {
		h.sync(c)
	}
}

// Live is the in-memory state of an online client.
type Live struct {
	Ready    bool            `json:"ready"`
	Ports    json.RawMessage `json:"ports"`
	Warnings []string        `json:"warnings"`
	Remote   string          `json:"remote"`
	BootID   string          `json:"boot_id"`
	Procs    json.RawMessage `json:"procs"` // last procs_report data, nil if never sent
}

// LiveState returns the live state or nil if the client is offline. A
// pending client has a live state that is never ready.
func (h *Hub) LiveState(clientID string) *Live {
	c := h.anyConn(clientID)
	if c == nil {
		return nil
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return &Live{Ready: c.Ready(), Ports: c.ports, Warnings: c.warnings, Remote: c.remote, BootID: c.hello.BootID, Procs: c.procs}
}

// OnlineIDs returns the ids of all live, approved clients.
func (h *Hub) OnlineIDs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make([]string, 0, len(h.byID))
	for id, c := range h.byID {
		if c.admitted.Load() {
			ids = append(ids, id)
		}
	}
	return ids
}
