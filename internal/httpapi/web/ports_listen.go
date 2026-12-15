package web

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

const (
	listenUnknown = iota
	listenOpen
	listenClosed
	listenAbsent
)

func stampLivePorts(body map[string]any, states []store.PortListen, access map[int]time.Time) {
	rows, ok := body["ports"].([]map[string]json.RawMessage)
	if !ok {
		body["open_count"] = 0
		body["ports"] = []map[string]json.RawMessage{}
		return
	}
	body["open_count"] = countOpenRows(rows)
	by := indexListen(states)
	kept := make([]map[string]json.RawMessage, 0, len(rows)+len(states))
	seen := map[int]bool{}
	for _, row := range rows {
		port := rawInt(row["port"])
		seen[port] = true
		st, found := by[port]
		if hideClosed(st, found, row) {
			continue
		}
		stampLiveRow(row, st, found, access)
		kept = append(kept, row)
	}
	for _, st := range states {
		if seen[st.Port] || st.Listening || st.Dismissed {
			continue
		}
		kept = append(kept, ghostPort(st, access))
	}
	body["ports"] = kept
}

func stampLiveRow(row map[string]json.RawMessage, st store.PortListen, ok bool, access map[int]time.Time) {
	port := rawInt(row["port"])
	var since, closed, last time.Time
	if ok {
		since, closed, last = st.ListenSince, st.ClosedAt, st.LastAccess
	}
	row["listen_since"] = rawTime(since)
	row["closed_at"] = rawTime(closed)
	row["last_access"] = rawTime(laterTime(pickAccess(last, access, port), rawTimeValue(row["last_access"])))
}

func withServerListen(rows []PortRow, states []store.PortListen, access map[int]time.Time) []PortRow {
	by := indexListen(states)
	seen := map[int]bool{}
	out := make([]PortRow, 0, len(rows)+len(states))
	for _, row := range rows {
		seen[row.Port] = true
		st, found := by[row.Port]
		if found && st.Dismissed && !st.Listening {
			continue
		}
		fillListen(&row, st, found, access)
		if found && !st.Listening {
			closed := false
			row.Open = &closed
		}
		out = append(out, row)
	}
	for _, st := range states {
		if seen[st.Port] || st.Listening || st.Dismissed {
			continue
		}
		out = append(out, ghostServerRow(st, access))
	}
	return out
}

func fillListen(row *PortRow, st store.PortListen, ok bool, access map[int]time.Time) {
	var since, closed, last time.Time
	if ok {
		since, closed, last = st.ListenSince, st.ClosedAt, st.LastAccess
	}
	row.ListenSince = timePtr(since)
	row.ClosedAt = timePtr(closed)
	row.LastAccess = timePtr(laterTime(pickAccess(last, access, row.Port), derefTime(row.LastAccess)))
}

func ghostServerRow(st store.PortListen, access map[int]time.Time) PortRow {
	closed := false
	row := PortRow{Port: st.Port, Open: &closed, Gone: true}
	fillListen(&row, st, true, access)
	return row
}

func ghostPort(st store.PortListen, access map[int]time.Time) map[string]json.RawMessage {
	row := map[string]json.RawMessage{
		"port": rawNum(st.Port), "tcp": json.RawMessage("null"), "udp": json.RawMessage("null"),
		"open": json.RawMessage("false"), "mode": json.RawMessage(`""`),
		"configured": json.RawMessage("false"), "protected": json.RawMessage("false"),
		"mac_only": json.RawMessage("false"), "whitelist": json.RawMessage("0"), "blacklist": json.RawMessage("0"),
		"public_whitelist": json.RawMessage("0"), "public_blacklist": json.RawMessage("0"),
		"sampling": json.RawMessage("null"), "procs": json.RawMessage("null"), "gone": json.RawMessage("true"),
	}
	stampLiveRow(row, st, true, access)
	return row
}

func hideClosed(st store.PortListen, ok bool, row map[string]json.RawMessage) bool {
	if !ok || !st.Dismissed {
		return false
	}
	open, known := rawBool(row["open"])
	return !known || !open
}

func countOpenRows(rows []map[string]json.RawMessage) int {
	n := 0
	for _, row := range rows {
		if open, known := rawBool(row["open"]); known && open {
			n++
		}
	}
	return n
}

func indexListen(rows []store.PortListen) map[int]store.PortListen {
	out := make(map[int]store.PortListen, len(rows))
	for _, row := range rows {
		out[row.Port] = row
	}
	return out
}

func pickAccess(stored time.Time, sampled map[int]time.Time, port int) time.Time {
	return laterTime(stored, sampled[port])
}

func laterTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func derefTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func rawTimeValue(raw json.RawMessage) time.Time {
	if len(raw) == 0 || string(raw) == "null" {
		return time.Time{}
	}
	var t time.Time
	if json.Unmarshal(raw, &t) != nil {
		return time.Time{}
	}
	return t
}

// sortLiveBody orders a live ports payload by recent access.
func sortLiveBody(body map[string]any) {
	rows, ok := body["ports"].([]map[string]json.RawMessage)
	if !ok {
		return
	}
	slices.SortStableFunc(rows, func(a, b map[string]json.RawMessage) int {
		return cmpAccess(portBeforeLive(a, b), portBeforeLive(b, a))
	})
}

func portBeforeLive(a, b map[string]json.RawMessage) bool {
	ao, aok := rawBool(a["open"])
	bo, bok := rawBool(b["open"])
	return accessBefore(rawTimeValue(a["last_access"]), rawTimeValue(b["last_access"]), aok && ao, bok && bo, rawInt(a["port"]), rawInt(b["port"]))
}

// sortServerPorts orders offline rows the same way as a live snapshot.
func sortServerPorts(rows []PortRow) {
	slices.SortStableFunc(rows, func(a, b PortRow) int {
		return cmpAccess(portBeforeRow(a, b), portBeforeRow(b, a))
	})
}

func portBeforeRow(a, b PortRow) bool {
	aOpen := a.Open != nil && *a.Open
	bOpen := b.Open != nil && *b.Open
	return accessBefore(derefTime(a.LastAccess), derefTime(b.LastAccess), aOpen, bOpen, a.Port, b.Port)
}

func cmpAccess(aBeforeB, bBeforeA bool) int {
	if aBeforeB {
		return -1
	}
	if bBeforeA {
		return 1
	}
	return 0
}

// accessBefore reports whether a is listed above b.
// A known access time beats none, and a later time beats an earlier one.
// With the same time, a listening port comes first, then the lower port number.
func accessBefore(aAt, bAt time.Time, aOpen, bOpen bool, aPort, bPort int) bool {
	aKnown, bKnown := !aAt.IsZero(), !bAt.IsZero()
	if aKnown != bKnown {
		return aKnown
	}
	if aKnown && !aAt.Equal(bAt) {
		return aAt.After(bAt)
	}
	if aOpen != bOpen {
		return aOpen
	}
	return aPort < bPort
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func rawTime(t time.Time) json.RawMessage {
	if t.IsZero() {
		return json.RawMessage("null")
	}
	b, _ := json.Marshal(t.UTC())
	return b
}

func rawNum(n int) json.RawMessage {
	b, _ := json.Marshal(n)
	return b
}

func rawInt(raw json.RawMessage) int {
	var n int
	json.Unmarshal(raw, &n)
	return n
}

func rawBool(raw json.RawMessage) (bool, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return false, false
	}
	var b bool
	if json.Unmarshal(raw, &b) != nil {
		return false, false
	}
	return b, true
}

func (s *Server) deletePort(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	port, err := pathInt(r, "port")
	if err != nil || port < 1 || port > 65535 {
		return badRequest("端口必须在 1-65535")
	}
	if slices.Contains(hub.ClientCtx(c).Protected, port) {
		return errf(http.StatusBadRequest, "protected_port", "受保护端口不能删除")
	}
	if open, known := s.portIsOpen(r.Context(), c.ID, port); !known || open {
		return errf(http.StatusConflict, "port_open", "只能删除未监听的端口")
	}
	if err := s.dropConfiguredPort(r, rc, c, port); err != nil {
		return err
	}
	if err := s.Store.DismissPortListen(r.Context(), c.ID, port); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) dropConfiguredPort(r *http.Request, rc *reqCtx, c *store.Client, port int) error {
	p, err := policy.Parse(c.Policy)
	if err != nil {
		return err
	}
	if p.Port(port) == nil {
		return nil
	}
	_, err = s.Hub.UpdatePolicy(r.Context(), c.ID, rc.User.Itcode, func(p *policy.Policy) error {
		return removePolicyPort(p, port)
	})
	return hubErr(err)
}

func removePolicyPort(p *policy.Policy, n int) error {
	next := make([]policy.Port, 0, len(p.Ports))
	found := false
	for _, pp := range p.Ports {
		if pp.Port == n {
			found = true
			continue
		}
		next = append(next, pp)
	}
	if !found {
		return policy.Errf(policy.CodeNotFound, "port %d is not configured", n)
	}
	p.Ports = next
	return nil
}

func (s *Server) portIsOpen(ctx context.Context, clientID string, port int) (bool, bool) {
	switch snapshotListen(s.Hub.PortsSnapshot(clientID), port) {
	case listenOpen:
		return true, true
	case listenClosed, listenAbsent:
		return false, true
	default:
		row, err := s.Store.PortListen(ctx, clientID, port)
		if err != nil {
			return false, false
		}
		return row.Listening, true
	}
}

func snapshotListen(snap json.RawMessage, port int) int {
	var body struct {
		Ports []struct {
			Port int             `json:"port"`
			Open json.RawMessage `json:"open"`
		} `json:"ports"`
	}
	if len(snap) == 0 || json.Unmarshal(snap, &body) != nil || body.Ports == nil {
		return listenUnknown
	}
	for _, row := range body.Ports {
		if row.Port != port {
			continue
		}
		open, known := rawBool(row.Open)
		if !known {
			return listenUnknown
		}
		if open {
			return listenOpen
		}
		return listenClosed
	}
	return listenAbsent
}
