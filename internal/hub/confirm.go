package hub

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/wjzhangq/portguards/internal/policy"
)

// confirmPorts asks the client for every managed port after a policy change.
// One list command covers all ports; config_get would be one round trip each.
// A failure leaves the previous snapshot in place and does not fail the command.
func (h *Hub) confirmPorts(c *Conn, operator string, fallbackRev int64) {
	reply, err := c.request("cmd", cmdMsg{Cmd: "list", Operator: operator, Args: map[string]any{}})
	if err != nil {
		slog.Warn("port execution check failed", "client_id", c.clientID, "err", err)
		return
	}
	rev, rows, err := listedPorts(reply.Data)
	if err != nil {
		slog.Warn("port execution check failed", "client_id", c.clientID, "err", err)
		return
	}
	if rev == 0 {
		rev = fallbackRev
	}
	c.noteChecked(rev, rows)
}

func listedPorts(data json.RawMessage) (int64, []policy.ObservedPort, error) {
	var res Result
	if err := json.Unmarshal(data, &res); err != nil {
		return 0, nil, fmt.Errorf("decode list result: %w", err)
	}
	if !res.OK {
		return res.Revision, nil, fmt.Errorf("list: %s", errText(res.Error))
	}
	var body struct {
		Ports []policy.ObservedPort `json:"ports"`
	}
	if len(res.Result) == 0 || json.Unmarshal(res.Result, &body) != nil || body.Ports == nil {
		return res.Revision, nil, fmt.Errorf("list result has no ports")
	}
	return res.Revision, body.Ports, nil
}

// notePortsReport keeps the newest ports_report. An older revision cannot
// overwrite a newer one.
func (c *Conn) notePortsReport(data json.RawMessage) {
	var head struct {
		Revision int64 `json:"revision"`
	}
	if json.Unmarshal(data, &head) != nil {
		return
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if head.Revision >= c.portsRev {
		c.ports = data
		c.portsRev = head.Revision
	}
}

// notePortListen stores listen_since, closed_at and last_access from a report.
// A store failure leaves the live snapshot in place.
func (c *Conn) notePortListen(data json.RawMessage) {
	if c.clientID == "" || c.h == nil || c.h.st == nil {
		return
	}
	if err := c.h.st.ApplyPortReport(c.ctx, c.clientID, data, c.h.now()); err != nil {
		slog.Warn("port listen update failed", "client_id", c.clientID, "err", err)
	}
}

// noteChecked stores the snapshot from an explicit list command.
func (c *Conn) noteChecked(rev int64, ports []policy.ObservedPort) {
	raw, err := json.Marshal(policy.Observation{Revision: rev, Ports: ports})
	if err != nil {
		return
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if rev >= c.checkedRev {
		c.checked = raw
		c.checkedRev = rev
	}
}

// bestSnapshot is the newest port view. At the same revision the pushed
// ports_report wins, because it also carries listen state.
func (c *Conn) bestSnapshot() json.RawMessage {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if c.checkedRev > c.portsRev && len(c.checked) > 0 {
		return c.checked
	}
	if len(c.ports) > 0 {
		return c.ports
	}
	return c.checked
}

// PortsSnapshot returns the newest port view of an online client, or nil.
func (h *Hub) PortsSnapshot(clientID string) json.RawMessage {
	c := h.conn(clientID)
	if c == nil {
		return nil
	}
	return c.bestSnapshot()
}
