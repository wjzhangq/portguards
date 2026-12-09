package web

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
)

// PortRow mirrors a ports_report row; built from the stored policy when offline.
type PortRow struct {
	Port       int              `json:"port"`
	TCP        *bool            `json:"tcp"`
	UDP        *bool            `json:"udp"`
	Open       *bool            `json:"open"`
	Mode       policy.Mode      `json:"mode"`
	Configured bool             `json:"configured"`
	Protected  bool             `json:"protected"`
	MacOnly    bool             `json:"mac_only"`
	Whitelist  int              `json:"whitelist"`
	Blacklist  int              `json:"blacklist"`
	Sampling   *policy.Sampling `json:"sampling"`
}

// ServerPortRows renders the stored policy as port rows.
func ServerPortRows(p policy.Policy, protected []int) []PortRow {
	rows := make([]PortRow, 0, len(p.Ports))
	for _, pp := range p.Ports {
		rows = append(rows, PortRow{Port: pp.Port, Mode: p.EffectiveMode(pp.Port), Configured: true,
			Protected: slices.Contains(protected, pp.Port), MacOnly: pp.MacOnly, Whitelist: len(pp.Whitelist),
			Blacklist: len(pp.Blacklist), Sampling: pp.Sampling})
	}
	return rows
}

func (s *Server) listPorts(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	if live := s.Hub.LiveState(c.ID); live != nil && len(live.Ports) > 0 {
		var rep struct {
			Revision int64           `json:"revision"`
			Ports    json.RawMessage `json:"ports"`
		}
		json.Unmarshal(live.Ports, &rep)
		writeJSON(w, http.StatusOK, map[string]any{"source": "live", "revision": rep.Revision, "ports": rawOrNull(rep.Ports)})
		return nil
	}
	p, err := policy.Parse(c.Policy)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"source": "server", "revision": c.Revision,
		"ports": ServerPortRows(p, hub.ClientCtx(c).Protected)})
	return nil
}

type livePort struct {
	Mode      policy.Mode   `json:"mode"`
	Whitelist []policy.Rule `json:"whitelist"`
	Blacklist []policy.Rule `json:"blacklist"`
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
	out := map[string]any{"server": server, "live": nil, "pending": c.Revision != c.AppliedRevision, "live_error": nil}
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
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
