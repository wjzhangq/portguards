package hub

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

// handleOp merges one client op into the server policy (protocol.md 6.5),
// sends op_ack and reports whether a sync must follow.
func (h *Hub) handleOp(c *Conn, ph *phase, env Envelope) bool {
	var op Op
	if err := json.Unmarshal(env.Data, &op); err != nil || op.Seq <= 0 {
		slog.Warn("ignoring malformed op", "client_ip", c.hello.ClientIP)
		return false
	}
	ctx := context.Background()
	unlock, err := h.lock(c.ctx, c.clientID)
	if err != nil {
		return false
	}
	defer unlock()
	row, err := h.st.ClientByID(ctx, c.clientID)
	if err != nil {
		slog.Error("load client failed", "client_id", c.clientID, "err", err)
		return false
	}
	if op.Seq <= row.AckedSeq {
		c.send("op_ack", env.ID, OpAck{AckedSeq: row.AckedSeq, Revision: row.Revision,
			Results: []OpResult{{Seq: op.Seq, Accepted: true}}})
		return false
	}
	before, _ := policy.Parse(row.Policy)
	firstJoin := !row.HasPolicy
	after, err := h.mergeOp(c, row, before, op)
	res := OpResult{Seq: op.Seq, Accepted: err == nil}
	if err != nil {
		res.Reason = err.Error()
	}
	needSync := err != nil || (!firstJoin && op.BaseRevision != row.Revision)
	f := store.Fields{"acked_seq": op.Seq}
	if res.Accepted {
		if firstJoin {
			row.Revision = c.hello.Revision
		}
		row.Revision++
		pb, _ := json.Marshal(after)
		f["policy"], f["revision"], f["has_policy"] = pb, row.Revision, true
		if !needSync {
			f["applied_revision"] = row.Revision
		}
	}
	if err := h.st.UpdateClientFields(ctx, c.clientID, f); err != nil {
		slog.Error("store op failed", "client_id", c.clientID, "err", err)
		return false
	}
	h.auditOp(ctx, c, op, res, row.Revision)
	if res.Accepted && h.OnPolicyChanged != nil {
		h.OnPolicyChanged(c.clientID, before, after)
	}
	c.send("op_ack", env.ID, OpAck{AckedSeq: op.Seq, Revision: row.Revision, Results: []OpResult{res}})
	h.advancePhase(ph, op, res.Accepted)
	return needSync
}

func (h *Hub) advancePhase(ph *phase, op Op, accepted bool) {
	switch {
	case ph.snapshot:
		if op.Source == "snapshot" && accepted {
			ph.snapshot, ph.syncDue = false, true
		}
	case ph.catchUp:
		if op.Seq >= ph.target {
			ph.catchUp, ph.syncDue = false, true
		}
	}
}

// mergeOp computes the policy after op, validating like the client but
// without the force confirmation.
func (h *Hub) mergeOp(c *Conn, row *store.Client, cur policy.Policy, op Op) (policy.Policy, error) {
	ctx := policy.Ctx{Protected: c.hello.ProtectedPorts}
	switch op.Source {
	case "snapshot", "reload":
		p, err := policy.Parse(op.Policy)
		if err != nil || len(op.Policy) == 0 {
			return cur, policy.Errf(policy.CodeInvalidArgument, "%s op has no valid policy", op.Source)
		}
		if !row.HasPolicy {
			// The first-join snapshot is the client's real state; keep it even if
			// our validation disagrees, otherwise sync would wipe its rules.
			return p, nil
		}
		return p, policy.Validate(p, ctx)
	case "pgctl":
		if !row.HasPolicy {
			return cur, policy.Errf(policy.CodeInvalidArgument, "server has no policy yet, snapshot required")
		}
		req, err := policy.ParseRequest(op.Request)
		if err != nil {
			return cur, err
		}
		return policy.Apply(cur, req, policy.Opts{Ctx: ctx, Now: h.now(), SkipForce: true, ExpiresAt: op.ExpiresAt})
	}
	return cur, policy.Errf(policy.CodeInvalidArgument, "unknown op source %q", op.Source)
}

func (h *Hub) auditOp(ctx context.Context, c *Conn, op Op, res OpResult, rev int64) {
	detail := map[string]any{"seq": op.Seq, "source": op.Source, "user": op.User, "at": op.At,
		"base_revision": op.BaseRevision, "revision": rev}
	if len(op.Request) > 0 {
		detail["request"] = op.Request
	}
	if op.ExpiresAt != nil {
		detail["expires_at"] = op.ExpiresAt
	}
	if res.Reason != "" {
		detail["reason"] = res.Reason
	}
	h.audit.Log(ctx, audit.Entry{Actor: audit.ClientActor(c.hello.ClientIP), ClientID: c.clientID,
		Action: "op", Detail: detail, OK: res.Accepted})
}
