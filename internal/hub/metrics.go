package hub

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
)

// SetMetricsInterval stores secs (0, 300, or 3600). A live client that lists
// metrics_interval is updated first; the row changes only after cmd_result ok.
// Offline clients are saved immediately and learn the value from the next welcome.
// The bool is true when the client was offline.
func (h *Hub) SetMetricsInterval(ctx context.Context, clientID, operator string, secs int) (bool, error) {
	if !store.ValidMetricsInterval(secs) {
		return false, &ErrorObj{Code: "invalid_argument", Message: "metrics interval must be 0, 300, or 3600"}
	}
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return false, err
	}
	defer unlock()
	return h.setMetricsInterval(ctx, clientID, operator, secs)
}

func (h *Hub) setMetricsInterval(ctx context.Context, clientID, operator string, secs int) (offline bool, err error) {
	defer h.auditMetrics(ctx, operator, clientID, "metrics_interval", map[string]any{"secs": secs}, &err)
	row, err := h.st.ClientByID(ctx, clientID)
	if err != nil {
		return false, err
	}
	if row.Approval != store.ApprovalApproved {
		return false, ErrClientNotApproved
	}
	c := h.conn(clientID)
	if c != nil && !c.hello.Supports("metrics_interval") {
		return false, ErrUnsupportedCommand
	}
	if c != nil {
		if err = h.sendMetricsInterval(c, operator, secs); err != nil {
			return false, err
		}
	}
	if err = h.st.SetMetricsInterval(ctx, clientID, secs); err != nil {
		return false, err
	}
	return c == nil, nil
}

func (h *Hub) sendMetricsInterval(c *Conn, operator string, secs int) error {
	reply, err := c.request("cmd", cmdMsg{Cmd: "metrics_interval", Operator: operator, Args: map[string]any{"secs": secs}})
	if err != nil {
		return err
	}
	return cmdOK(reply)
}

// QueryMetrics asks a live client for a snapshot and stores it.
func (h *Hub) QueryMetrics(ctx context.Context, clientID, operator string) (store.HostMetrics, error) {
	c := h.conn(clientID)
	if c == nil {
		return store.HostMetrics{}, ErrOffline
	}
	if !c.hello.Supports("metrics") {
		return store.HostMetrics{}, ErrUnsupportedCommand
	}
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return store.HostMetrics{}, err
	}
	defer unlock()
	return h.queryMetrics(ctx, c, operator)
}

func (h *Hub) queryMetrics(ctx context.Context, c *Conn, operator string) (m store.HostMetrics, err error) {
	defer h.auditMetrics(ctx, operator, c.clientID, "metrics", nil, &err)
	reply, err := c.request("cmd", cmdMsg{Cmd: "metrics", Operator: operator, Args: map[string]any{}})
	if err != nil {
		return store.HostMetrics{}, err
	}
	res, err := decodeResult(reply)
	if err != nil {
		return store.HostMetrics{}, err
	}
	m, err = store.ParseHostMetrics(res.Result, h.now())
	if err != nil {
		return store.HostMetrics{}, err
	}
	if err = h.st.ReplaceHostMetrics(ctx, c.clientID, m); err != nil {
		return store.HostMetrics{}, err
	}
	return m, nil
}

func (h *Hub) handleMetricsReport(c *Conn, env Envelope) {
	snap, err := store.ParseHostMetrics(env.Data, h.now())
	if err != nil {
		slog.Warn("dropping metrics_report", "mac", c.hello.MAC, "err", err)
		return
	}
	if err := h.st.ReplaceHostMetrics(context.Background(), c.clientID, snap); err != nil {
		slog.Error("store host metrics failed", "client_id", c.clientID, "err", err)
	}
}

func cmdOK(reply Envelope) error {
	res, err := decodeResult(reply)
	if err != nil {
		return err
	}
	if !res.OK {
		return resultErr(res)
	}
	return nil
}

func decodeResult(reply Envelope) (Result, error) {
	var res Result
	if err := json.Unmarshal(reply.Data, &res); err != nil {
		return Result{}, ErrTimeout
	}
	return res, nil
}

func (h *Hub) auditMetrics(ctx context.Context, operator, clientID, action string, detail any, errp *error) {
	h.audit.Log(ctx, audit.Entry{Actor: operator, ClientID: clientID, Action: action, Detail: detail, OK: errp == nil || *errp == nil})
}
