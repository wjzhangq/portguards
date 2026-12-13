package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

// ErrNoPolicy means the client has never uploaded its snapshot.
var ErrNoPolicy = errors.New("client has not uploaded its policy yet")

// Outcome describes how a command was carried out.
type Outcome struct {
	Result   Result `json:"result"`
	Revision int64  `json:"revision"`
	// Offline is true when the change was stored on the server only and
	// will reach the client with the next sync.
	Offline bool `json:"offline"`
	// Execution is the per-port result of the change. PublicExecution is the
	// host-level lists. Both are empty for queries.
	Execution       []policy.PortExec `json:"execution,omitempty"`
	PublicExecution policy.PortExec   `json:"public_execution,omitempty"`
}

type cmdMsg struct {
	Cmd      string         `json:"cmd"`
	Revision int64          `json:"revision,omitempty"`
	Operator string         `json:"operator,omitempty"`
	Args     map[string]any `json:"args"`
}

// Do runs a command for operator. Mutating commands are validated against
// the server policy first; while the client is offline (or not synced) they
// change only the server policy. Commands to one client are serialized.
func (h *Hub) Do(ctx context.Context, clientID, operator string, req policy.Request) (Outcome, error) {
	return h.do(ctx, clientID, operator, req, false)
}

// DoLive is like Do but never stores a change for later: if the client is
// not online and synced it returns ErrOffline and leaves the policy as is.
func (h *Hub) DoLive(ctx context.Context, clientID, operator string, req policy.Request) (Outcome, error) {
	return h.do(ctx, clientID, operator, req, true)
}

func (h *Hub) do(ctx context.Context, clientID, operator string, req policy.Request, live bool) (Outcome, error) {
	if !policy.IsMutating(req.Cmd) {
		return h.query(ctx, clientID, operator, req)
	}
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return Outcome{}, err
	}
	row, before, next, err := h.prepare(ctx, clientID, req)
	if err != nil {
		unlock()
		h.auditCmd(ctx, operator, clientID, req, 0, err)
		return Outcome{}, err
	}
	c := h.conn(clientID)
	if live && (c == nil || !c.Ready()) {
		unlock()
		return Outcome{}, ErrOffline
	}
	if c == nil || !c.Ready() {
		out, err := h.storeOffline(ctx, row, before, next)
		unlock()
		h.auditCmd(ctx, operator, clientID, req, out.Revision, err)
		if err == nil && c != nil {
			c.requestSync() // connected but not synced: try to converge now
		}
		return out, err
	}
	out, resync, err := h.sendCmd(ctx, c, row, before, next, operator, req)
	unlock()
	h.auditCmd(ctx, operator, clientID, req, row.Revision+1, err)
	if resync {
		c.requestSync()
	}
	return out, err
}

// prepare loads the client and applies req to a copy of its policy.
func (h *Hub) prepare(ctx context.Context, clientID string, req policy.Request) (*store.Client, policy.Policy, policy.Policy, error) {
	row, err := h.st.ClientByID(ctx, clientID)
	if err != nil {
		return nil, policy.Policy{}, policy.Policy{}, err
	}
	if !row.HasPolicy {
		return nil, policy.Policy{}, policy.Policy{}, ErrNoPolicy
	}
	before, err := policy.Parse(row.Policy)
	if err != nil {
		return nil, policy.Policy{}, policy.Policy{}, err
	}
	next, err := policy.Apply(before, req, policy.Opts{Ctx: ClientCtx(row), Now: h.now()})
	return row, before, next, err
}

// ClientCtx returns the local constraints the client reported in hello.
func ClientCtx(row *store.Client) policy.Ctx {
	var pp []int
	json.Unmarshal(row.ProtectedPorts, &pp)
	return policy.Ctx{Protected: pp}
}

func (h *Hub) storeOffline(ctx context.Context, row *store.Client, before, next policy.Policy) (Outcome, error) {
	pb, _ := json.Marshal(next)
	rev := row.Revision + 1
	if err := h.st.UpdateClientFields(ctx, row.ID, store.Fields{"policy": pb, "revision": rev}); err != nil {
		return Outcome{}, err
	}
	if h.OnPolicyChanged != nil {
		h.OnPolicyChanged(row.ID, before, next)
	}
	exec, public := policy.Execution(next, rev, row.AppliedRevision, nil)
	return Outcome{Revision: rev, Offline: true, Result: Result{OK: true, Revision: rev},
		Execution: exec, PublicExecution: public}, nil
}

// sendCmd delivers a mutating command; resync reports whether a sync must follow.
func (h *Hub) sendCmd(ctx context.Context, c *Conn, row *store.Client, before, next policy.Policy,
	operator string, req policy.Request) (Outcome, bool, error) {
	if !c.hello.Supports(req.Cmd) {
		return Outcome{}, false, ErrUnsupportedCommand
	}
	rev := row.Revision + 1
	reply, err := c.request("cmd", cmdMsg{Cmd: req.Cmd, Revision: rev, Operator: operator, Args: req.ArgsMap()})
	if err != nil {
		return Outcome{}, errors.Is(err, ErrTimeout), err
	}
	var res Result
	if err := json.Unmarshal(reply.Data, &res); err != nil {
		return Outcome{}, true, ErrTimeout
	}
	if !res.OK {
		if res.Error == nil {
			res.Error = &ErrorObj{Code: "internal", Message: "client reported failure without error"}
		}
		code := res.Error.Code
		return Outcome{Result: res}, code == "revision_mismatch" || code == "not_synced", res.Error
	}
	pb, _ := json.Marshal(next)
	if err := h.st.UpdateClientFields(ctx, row.ID, store.Fields{"policy": pb, "revision": rev,
		"applied_revision": res.Revision}); err != nil {
		slog.Error("store cmd result failed", "client_id", row.ID, "err", err)
		return Outcome{}, true, err
	}
	if h.OnPolicyChanged != nil {
		h.OnPolicyChanged(row.ID, before, next)
	}
	h.confirmPorts(c, operator, rev)
	exec, public := policy.Execution(next, rev, res.Revision, policy.ParseObservation(c.bestSnapshot()))
	return Outcome{Result: res, Revision: rev, Execution: exec, PublicExecution: public}, res.Revision != rev, nil
}

// query runs a read-only command (or sample_clear) on a live client.
func (h *Hub) query(ctx context.Context, clientID, operator string, req policy.Request) (Outcome, error) {
	c := h.conn(clientID)
	if c == nil {
		return Outcome{}, ErrOffline
	}
	if !c.hello.Supports(req.Cmd) {
		return Outcome{}, ErrUnsupportedCommand
	}
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return Outcome{}, err
	}
	defer unlock()
	reply, err := c.request("cmd", cmdMsg{Cmd: req.Cmd, Operator: operator, Args: req.ArgsMap()})
	if err != nil {
		return Outcome{}, err
	}
	var res Result
	if err := json.Unmarshal(reply.Data, &res); err != nil {
		return Outcome{}, err
	}
	if req.Cmd == "sample_clear" {
		h.auditCmd(ctx, operator, clientID, req, 0, resultErr(res))
	}
	if !res.OK {
		return Outcome{Result: res}, resultErr(res)
	}
	return Outcome{Result: res, Revision: res.Revision}, nil
}

func resultErr(res Result) error {
	if res.OK {
		return nil
	}
	if res.Error == nil {
		return &ErrorObj{Code: "internal", Message: "client reported failure"}
	}
	return res.Error
}

func (h *Hub) auditCmd(ctx context.Context, operator, clientID string, req policy.Request, rev int64, err error) {
	detail := map[string]any{"args": req.ArgsMap()}
	if rev > 0 {
		detail["revision"] = rev
	}
	if err != nil {
		detail["error"] = err.Error()
	}
	h.audit.Log(ctx, audit.Entry{Actor: operator, ClientID: clientID, Action: req.Cmd, Detail: detail, OK: err == nil})
}
