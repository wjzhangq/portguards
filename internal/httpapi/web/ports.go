package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
)

// PortRow mirrors a ports_report row; built from the stored policy when offline.
type PortRow struct {
	Port            int              `json:"port"`
	TCP             *bool            `json:"tcp"`
	UDP             *bool            `json:"udp"`
	Open            *bool            `json:"open"`
	Mode            policy.Mode      `json:"mode"`
	Configured      bool             `json:"configured"`
	Protected       bool             `json:"protected"`
	MacOnly         bool             `json:"mac_only"`
	Whitelist       int              `json:"whitelist"`
	Blacklist       int              `json:"blacklist"`
	PublicWhitelist int              `json:"public_whitelist"`
	PublicBlacklist int              `json:"public_blacklist"`
	Sampling        *policy.Sampling `json:"sampling"`
	ListenSince     *time.Time       `json:"listen_since"`
	ClosedAt        *time.Time       `json:"closed_at"`
	LastAccess      *time.Time       `json:"last_access"`
	TCPEstablished  *int64           `json:"tcp_established,omitempty"`
	UDPFlows        *int64           `json:"udp_flows,omitempty"`
	SessionSources  *int64           `json:"session_sources,omitempty"`
	Gone            bool             `json:"gone,omitempty"`
	Exec            string           `json:"exec,omitempty"`
	ExecDetail      string           `json:"exec_detail,omitempty"`
	Procs           []hub.ProcRow    `json:"procs"` // always null: process info is live only
}

// ServerPortRows renders the stored policy as port rows.
func ServerPortRows(p policy.Policy, protected []int) []PortRow {
	rows := make([]PortRow, 0, len(p.Ports))
	for _, pp := range p.Ports {
		rows = append(rows, PortRow{Port: pp.Port, Mode: p.EffectiveMode(pp.Port), Configured: true,
			Protected: slices.Contains(protected, pp.Port), MacOnly: pp.MacOnly, Whitelist: len(pp.Whitelist),
			Blacklist: len(pp.Blacklist), PublicWhitelist: len(p.PublicWhitelist), PublicBlacklist: len(p.PublicBlacklist),
			Sampling: pp.Sampling})
	}
	return rows
}

func (s *Server) listPorts(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	snap := s.Hub.PortsSnapshot(c.ID)
	p, perr := policy.Parse(c.Policy)
	var exec []policy.PortExec
	var public policy.PortExec
	if perr == nil {
		exec, public = policy.Execution(p, c.Revision, c.AppliedRevision, policy.ParseObservation(snap))
	}
	listens, err := s.Store.PortListens(r.Context(), c.ID)
	if err != nil {
		return err
	}
	access, err := s.Store.LatestAccessByPort(r.Context(), c.ID)
	if err != nil {
		return err
	}
	sessions, err := s.Store.SessionPorts(r.Context(), c.ID)
	if err != nil {
		return err
	}
	if len(snap) > 0 {
		var procs json.RawMessage
		if live := s.Hub.LiveState(c.ID); live != nil {
			procs = live.Procs
		}
		body := livePortsBody(snap, procs, exec, public)
		stampLivePorts(body, listens, access)
		stampSessionMaps(body, sessions)
		sortLiveBody(body)
		writeJSON(w, http.StatusOK, body)
		return nil
	}
	if perr != nil {
		return perr
	}
	rows := withSessions(withServerListen(ServerPortRows(p, hub.ClientCtx(c).Protected), listens, access), sessions)
	applyExec(rows, exec)
	sortServerPorts(rows)
	body := execFields(map[string]any{"source": "server", "revision": c.Revision, "ports": rows, "open_count": nil}, exec, public)
	writeJSON(w, http.StatusOK, body)
	return nil
}

// livePortsBody renders a client snapshot and stamps each row with exec status.
func livePortsBody(snap, procs json.RawMessage, exec []policy.PortExec, public policy.PortExec) map[string]any {
	var rep struct {
		Revision int64           `json:"revision"`
		Ports    json.RawMessage `json:"ports"`
	}
	json.Unmarshal(snap, &rep)
	out := execFields(map[string]any{"source": "live", "revision": rep.Revision, "ports": rawOrNull(rep.Ports),
		"procs_truncated": false}, exec, public)
	var rows []map[string]json.RawMessage
	if json.Unmarshal(rep.Ports, &rows) == nil && rows != nil {
		out["procs_truncated"] = attachProcs(rows, procs)
		attachExec(rows, exec)
		out["ports"] = rows
	}
	return out
}

func execFields(out map[string]any, exec []policy.PortExec, public policy.PortExec) map[string]any {
	if exec != nil {
		out["execution"] = exec
	}
	if public.Status != "" {
		out["public_execution"] = public
	}
	return out
}

func applyExec(rows []PortRow, exec []policy.PortExec) {
	by := map[int]policy.PortExec{}
	for _, e := range exec {
		by[e.Port] = e
	}
	for i := range rows {
		e, ok := by[rows[i].Port]
		if !ok {
			continue
		}
		rows[i].Exec = string(e.Status)
		rows[i].ExecDetail = e.Detail
	}
}

func attachExec(rows []map[string]json.RawMessage, exec []policy.PortExec) {
	by := map[int]policy.PortExec{}
	for _, e := range exec {
		by[e.Port] = e
	}
	for _, row := range rows {
		var port int
		json.Unmarshal(row["port"], &port)
		e, ok := by[port]
		if !ok {
			continue
		}
		row["exec"] = json.RawMessage(strconv.Quote(string(e.Status)))
		if e.Detail != "" {
			b, _ := json.Marshal(e.Detail)
			row["exec_detail"] = b
		}
	}
}

// attachProcs sets "procs" on each live port row from a procs_report. Rows get
// null when no report was received and [] when the port has no process.
// Proc rows are passed through raw so unknown fields survive.
func attachProcs(rows []map[string]json.RawMessage, procs json.RawMessage) (truncated bool) {
	var rep struct {
		Procs     []json.RawMessage `json:"procs"`
		Truncated bool              `json:"truncated"`
	}
	if len(procs) == 0 || json.Unmarshal(procs, &rep) != nil {
		for _, row := range rows {
			row["procs"] = json.RawMessage("null")
		}
		return false
	}
	byPort := map[int][]json.RawMessage{}
	for _, raw := range rep.Procs {
		var key struct {
			Port int `json:"port"`
		}
		if json.Unmarshal(raw, &key) == nil {
			byPort[key.Port] = append(byPort[key.Port], raw)
		}
	}
	for _, row := range rows {
		var port int
		json.Unmarshal(row["port"], &port)
		list := byPort[port]
		if list == nil {
			list = []json.RawMessage{}
		}
		b, _ := json.Marshal(list)
		row["procs"] = b
	}
	return rep.Truncated
}

type livePort struct {
	Mode            policy.Mode   `json:"mode"`
	Whitelist       []policy.Rule `json:"whitelist"`
	Blacklist       []policy.Rule `json:"blacklist"`
	PublicWhitelist []policy.Rule `json:"public_whitelist,omitempty"`
	PublicBlacklist []policy.Rule `json:"public_blacklist,omitempty"`
}

func sameRules(a, b []policy.Rule) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(r policy.Rule) string { t, _ := r.Target.Normalize(); return t.String() }
	set := map[string]bool{}
	for _, r := range a {
		set[key(r)] = true
	}
	for _, r := range b {
		if !set[key(r)] {
			return false
		}
	}
	return true
}

// getPort returns the stored port config and, when online, the live one from
// config_get; pending is true when they differ.
func (s *Server) getPort(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	port, err := pathInt(r, "port")
	if err != nil || port < 1 || port > 65535 {
		return badRequest("端口必须在 1-65535")
	}
	p, err := policy.Parse(c.Policy)
	if err != nil {
		return err
	}
	server := policy.Port{Port: port, Mode: p.EffectiveMode(port)}
	if pp := p.Port(port); pp != nil {
		server = *pp
		server.Mode = p.EffectiveMode(port)
	}
	// Host-level lists are not part of a port config: they apply to every port
	// and survive mode changes, so they travel in their own object.
	public := map[string]any{"whitelist": rulesOrEmpty(p.PublicWhitelist), "blacklist": rulesOrEmpty(p.PublicBlacklist)}
	out := map[string]any{"server": server, "public": public, "live": nil,
		"pending": c.Revision != c.AppliedRevision, "live_error": nil}
	if s.Hub.Online(c.ID) {
		res, err := s.Hub.Do(r.Context(), c.ID, rc.User.Itcode, policy.Request{Cmd: "config_get", Args: policy.Args{Port: port}})
		if err != nil {
			out["live_error"] = err.Error()
		} else {
			var lp livePort
			json.Unmarshal(res.Result.Result, &lp)
			out["live"] = res.Result.Result
			if lp.Mode != server.Mode || !sameRules(lp.Whitelist, server.Whitelist) || !sameRules(lp.Blacklist, server.Blacklist) {
				out["pending"] = true
			}
			// Older clients omit the public lists from config_get; only compare
			// them when the client actually reported them.
			if hasPublicLists(res.Result.Result) &&
				(!sameRules(lp.PublicWhitelist, p.PublicWhitelist) || !sameRules(lp.PublicBlacklist, p.PublicBlacklist)) {
				out["pending"] = true
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// rulesOrEmpty renders a rule list as [] instead of null so the admin console
// can always iterate it.
func rulesOrEmpty(rs []policy.Rule) []policy.Rule {
	if rs == nil {
		return []policy.Rule{}
	}
	return rs
}

// hasPublicLists reports whether a config_get result carries either public list.
func hasPublicLists(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
		return false
	}
	_, hasW := m["public_whitelist"]
	_, hasB := m["public_blacklist"]
	return hasW || hasB
}
