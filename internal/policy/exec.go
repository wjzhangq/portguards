package policy

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// ExecStatus is how a stored port configuration lines up with the client.
type ExecStatus string

const (
	ExecApplied  ExecStatus = "applied"  // client reported this revision and it matches
	ExecPending  ExecStatus = "pending"  // server revision is not on the client yet
	ExecDiverged ExecStatus = "diverged" // client reported this revision but it differs
	ExecUnknown  ExecStatus = "unknown"  // revision is applied, ports were not observed
)

// PortExec is the execution status of one configured port.
// Port is 0 for the host-level public lists.
type PortExec struct {
	Port   int        `json:"port,omitempty"`
	Status ExecStatus `json:"status"`
	Detail string     `json:"detail,omitempty"`
}

// ObservedPort is one row of ports_report or the list command (protocol.md 7.1, 8.2).
// Whitelist and Blacklist are entry counts. Public counts are nil when the
// client did not send them (older agents).
type ObservedPort struct {
	Port            int        `json:"port"`
	Mode            Mode       `json:"mode"`
	Configured      bool       `json:"configured"`
	MacOnly         bool       `json:"mac_only"`
	Whitelist       int        `json:"whitelist"`
	Blacklist       int        `json:"blacklist"`
	PublicWhitelist *int       `json:"public_whitelist,omitempty"`
	PublicBlacklist *int       `json:"public_blacklist,omitempty"`
	Sampling        *Sampling  `json:"sampling"`
	ListenSince     *time.Time `json:"listen_since,omitempty"`
	ClosedAt        *time.Time `json:"closed_at,omitempty"`
	LastAccess      *time.Time `json:"last_access,omitempty"`
}

// Observation is a client snapshot of every managed port at one revision.
type Observation struct {
	Revision int64          `json:"revision"`
	Ports    []ObservedPort `json:"ports"`
}

// ParseObservation decodes a ports_report body or a stored list snapshot.
// It returns nil when the document has no ports array.
func ParseObservation(raw json.RawMessage) *Observation {
	if len(raw) == 0 {
		return nil
	}
	var obs Observation
	if json.Unmarshal(raw, &obs) != nil || obs.Ports == nil {
		return nil
	}
	return &obs
}

// Execution compares the stored policy with what the client last reported.
// serverRev is the revision stored for p. appliedRev is the revision the
// client has acknowledged. obs is nil when this revision was never listed.
func Execution(p Policy, serverRev, appliedRev int64, obs *Observation) ([]PortExec, PortExec) {
	switch {
	case serverRev > appliedRev:
		return markAll(p, ExecPending, "waiting for the client to apply this revision")
	case obs == nil || obs.Revision < appliedRev:
		return markAll(p, ExecUnknown, "client has not reported this revision")
	default:
		return comparePorts(p, obs.Ports), comparePublic(p, obs.Ports)
	}
}

func markAll(p Policy, status ExecStatus, detail string) ([]PortExec, PortExec) {
	out := make([]PortExec, 0, len(p.Ports))
	for _, port := range p.Ports {
		out = append(out, PortExec{Port: port.Port, Status: status, Detail: detail})
	}
	return out, PortExec{Status: status, Detail: detail}
}

func comparePorts(p Policy, rows []ObservedPort) []PortExec {
	out := make([]PortExec, 0, len(p.Ports))
	for i := range p.Ports {
		out = append(out, comparePort(p, p.Ports[i], findObs(rows, p.Ports[i].Port)))
	}
	return out
}

func findObs(rows []ObservedPort, port int) *ObservedPort {
	for i := range rows {
		if rows[i].Port == port {
			return &rows[i]
		}
	}
	return nil
}

func comparePort(p Policy, exp Port, got *ObservedPort) PortExec {
	pe := PortExec{Port: exp.Port, Status: ExecApplied}
	if got == nil {
		pe.Status = ExecDiverged
		pe.Detail = "not reported by the client"
		return pe
	}
	if d := portDetail(p, exp, got); d != "" {
		pe.Status = ExecDiverged
		pe.Detail = d
	}
	return pe
}

func portDetail(p Policy, exp Port, got *ObservedPort) string {
	mode := exp.Mode
	if mode == "" {
		mode = p.DefaultMode
	}
	switch {
	case got.Mode != mode:
		return fmt.Sprintf("mode is %s, server has %s", got.Mode, mode)
	case !got.Configured:
		return "not configured on the client"
	case got.MacOnly != exp.MacOnly:
		return fmt.Sprintf("mac_only is %t, server has %t", got.MacOnly, exp.MacOnly)
	case got.Whitelist != len(exp.Whitelist):
		return fmt.Sprintf("whitelist count is %d, server has %d", got.Whitelist, len(exp.Whitelist))
	case got.Blacklist != len(exp.Blacklist):
		return fmt.Sprintf("blacklist count is %d, server has %d", got.Blacklist, len(exp.Blacklist))
	default:
		return samplingDetail(exp.Sampling, got.Sampling)
	}
}

func samplingDetail(exp, got *Sampling) string {
	if exp == nil {
		return ""
	}
	if got == nil {
		return "sampling is not set on the client"
	}
	wantOn, gotOn := triBool(exp.Enabled, true), triBool(got.Enabled, true)
	if wantOn != gotOn {
		return fmt.Sprintf("sampling enabled is %t, server has %t", gotOn, wantOn)
	}
	if exp.Rate == nil || (got.Rate != nil && *got.Rate == *exp.Rate) {
		return ""
	}
	gotRate := "unset"
	if got.Rate != nil {
		gotRate = strconv.Itoa(*got.Rate)
	}
	return fmt.Sprintf("sampling rate is %s, server has %d", gotRate, *exp.Rate)
}

func triBool(v *bool, def bool) bool {
	if v == nil {
		return def
	}
	return *v
}

func comparePublic(p Policy, rows []ObservedPort) PortExec {
	w, b := publicCounts(rows)
	if w == nil || b == nil {
		return PortExec{Status: ExecUnknown, Detail: "client did not report host lists"}
	}
	if *w != len(p.PublicWhitelist) {
		return PortExec{Status: ExecDiverged, Detail: fmt.Sprintf("public whitelist count is %d, server has %d", *w, len(p.PublicWhitelist))}
	}
	if *b != len(p.PublicBlacklist) {
		return PortExec{Status: ExecDiverged, Detail: fmt.Sprintf("public blacklist count is %d, server has %d", *b, len(p.PublicBlacklist))}
	}
	return PortExec{Status: ExecApplied}
}

func publicCounts(rows []ObservedPort) (w, b *int) {
	for i := range rows {
		if rows[i].PublicWhitelist != nil {
			w = rows[i].PublicWhitelist
		}
		if rows[i].PublicBlacklist != nil {
			b = rows[i].PublicBlacklist
		}
	}
	return w, b
}
