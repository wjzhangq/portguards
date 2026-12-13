package hub

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

const (
	maxProcNames     = 64
	maxProcNameBytes = 64
	procFindParallel = 16

	procStatusOK          = "ok"
	procStatusOffline     = "offline"
	procStatusUnsupported = "unsupported"
	procStatusError       = "error"

	installedYes     = "yes"
	installedUnknown = "unknown"
)

// ProcHit is one running process returned by proc_find.
type ProcHit struct {
	PID       int       `json:"pid"`
	PPID      int       `json:"ppid"`
	Name      string    `json:"name"`
	Cmdline   string    `json:"cmdline"`
	Container *string   `json:"container"`
	StartTime time.Time `json:"start_time"`
}

// ProcNameResult is the check for one requested name on one machine.
type ProcNameResult struct {
	Name       string     `json:"name"`
	Installed  string     `json:"installed"`
	Running    bool       `json:"running"`
	Truncated  bool       `json:"truncated"`
	UptimeSecs *int64     `json:"uptime_secs,omitempty"`
	StartTime  *time.Time `json:"start_time,omitempty"`
	Procs      []ProcHit  `json:"procs"`
}

// ProcMachine is one approved client's proc_find outcome.
type ProcMachine struct {
	ClientID string           `json:"client_id"`
	Hostname string           `json:"hostname"`
	Remark   string           `json:"remark"`
	ClientIP string           `json:"client_ip"`
	MAC      string           `json:"mac"`
	Online   bool             `json:"online"`
	Status   string           `json:"status"`
	Error    string           `json:"error,omitempty"`
	Results  []ProcNameResult `json:"results,omitempty"`
}

// ProcFindReport is the result of checking names on every approved client.
type ProcFindReport struct {
	Names    []string      `json:"names"`
	Machines []ProcMachine `json:"machines"`
}

// FindProcsAll queries every approved client for names. One machine's failure
// does not fail the report. Invalid names fail before any command is sent.
func (h *Hub) FindProcsAll(ctx context.Context, operator string, names []string) (ProcFindReport, error) {
	names, err := normalizeProcNames(names)
	if err != nil {
		return ProcFindReport{}, err
	}
	rows, err := h.approvedClients(ctx)
	if err != nil {
		return ProcFindReport{}, err
	}
	return ProcFindReport{Names: names, Machines: h.fanoutProcFind(ctx, operator, names, rows)}, nil
}

func (h *Hub) approvedClients(ctx context.Context) ([]store.Client, error) {
	rows, err := h.st.ListClients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]store.Client, 0, len(rows))
	for _, row := range rows {
		if row.Approval == store.ApprovalApproved {
			out = append(out, row)
		}
	}
	return out, nil
}

func (h *Hub) fanoutProcFind(ctx context.Context, operator string, names []string, rows []store.Client) []ProcMachine {
	out := make([]ProcMachine, len(rows))
	var wg sync.WaitGroup
	sem := make(chan struct{}, procFindParallel)
	for i, row := range rows {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, row store.Client) {
			defer wg.Done()
			defer func() { <-sem }()
			out[i] = h.findProcsOne(ctx, operator, names, row)
		}(i, row)
	}
	wg.Wait()
	return out
}

func (h *Hub) findProcsOne(ctx context.Context, operator string, names []string, row store.Client) ProcMachine {
	m := procMachine(row)
	c := h.conn(row.ID)
	if c == nil {
		m.Status = procStatusOffline
		return m
	}
	m.Online = true
	if !c.hello.Supports("proc_find") {
		m.Status = procStatusUnsupported
		return m
	}
	raw, err := h.askProcFind(ctx, operator, row.ID, names)
	if err != nil {
		return procError(m, err)
	}
	results, err := parseProcFind(raw, names, h.now())
	if err != nil {
		return procError(m, err)
	}
	m.Status = procStatusOK
	m.Results = results
	return m
}

func (h *Hub) askProcFind(ctx context.Context, operator, clientID string, names []string) (json.RawMessage, error) {
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	c := h.conn(clientID)
	if c == nil {
		return nil, ErrOffline
	}
	if !c.hello.Supports("proc_find") {
		return nil, ErrUnsupportedCommand
	}
	msg := cmdMsg{Cmd: "proc_find", Operator: operator, Args: map[string]any{"names": names}}
	reply, err := c.request("cmd", msg)
	if err != nil {
		return nil, err
	}
	return reply.Data, nil
}

func procMachine(row store.Client) ProcMachine {
	return ProcMachine{
		ClientID: row.ID, Hostname: row.Hostname, Remark: row.Remark,
		ClientIP: row.ClientIP, MAC: row.MAC,
	}
}

func procError(m ProcMachine, err error) ProcMachine {
	m.Status = procStatusError
	switch {
	case errors.Is(err, ErrOffline):
		m.Online, m.Status = false, procStatusOffline
	case errors.Is(err, ErrUnsupportedCommand):
		m.Status = procStatusUnsupported
	case errors.Is(err, ErrTimeout):
		m.Error = "timeout"
	default:
		m.Error = err.Error()
	}
	return m
}

func normalizeProcNames(names []string) ([]string, error) {
	if len(names) < 1 || len(names) > maxProcNames {
		return nil, policy.Errf(policy.CodeInvalidArgument, "names must contain 1 to %d entries", maxProcNames)
	}
	out := make([]string, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if invalidProcName(name) {
			return nil, policy.Errf(policy.CodeInvalidArgument, "invalid process name %q", name)
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out, nil
}

func invalidProcName(name string) bool {
	if name == "" || len(name) > maxProcNameBytes {
		return true
	}
	return strings.ContainsRune(name, '/') || strings.ContainsRune(name, 0)
}

type procNameWire struct {
	Name      string     `json:"name"`
	Truncated bool       `json:"truncated"`
	Procs     []procWire `json:"procs"`
}

type procWire struct {
	PID       int     `json:"pid"`
	PPID      int     `json:"ppid"`
	Name      string  `json:"name"`
	Cmdline   string  `json:"cmdline"`
	Container *string `json:"container"`
	StartTime string  `json:"start_time"`
}

func parseProcFind(data json.RawMessage, names []string, now time.Time) ([]ProcNameResult, error) {
	var res Result
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	if !res.OK {
		return nil, resultErr(res)
	}
	var body struct {
		Type    string         `json:"type"`
		Results []procNameWire `json:"results"`
	}
	if json.Unmarshal(res.Result, &body) != nil || body.Type != "proc_find" {
		return nil, policy.Errf(policy.CodeInvalidArgument, "unexpected proc_find result")
	}
	byName := map[string]procNameWire{}
	for _, row := range body.Results {
		byName[row.Name] = row
	}
	out := make([]ProcNameResult, 0, len(names))
	for _, name := range names {
		out = append(out, summarizeProcName(name, byName[name], now))
	}
	return out, nil
}

func summarizeProcName(name string, row procNameWire, now time.Time) ProcNameResult {
	out := ProcNameResult{Name: name, Installed: installedUnknown, Procs: []ProcHit{}}
	out.Truncated = row.Truncated
	var earliest time.Time
	for _, p := range row.Procs {
		hit, started := procHit(p)
		out.Procs = append(out.Procs, hit)
		if started && (earliest.IsZero() || hit.StartTime.Before(earliest)) {
			earliest = hit.StartTime
		}
	}
	if len(out.Procs) == 0 {
		return out
	}
	out.Installed, out.Running = installedYes, true
	if earliest.IsZero() {
		return out
	}
	secs := int64(now.Sub(earliest).Seconds())
	if secs < 0 {
		secs = 0
	}
	out.UptimeSecs = &secs
	started := earliest.UTC()
	out.StartTime = &started
	return out
}

func procHit(p procWire) (ProcHit, bool) {
	hit := ProcHit{PID: p.PID, PPID: p.PPID, Name: p.Name, Cmdline: p.Cmdline, Container: p.Container}
	started, err := time.Parse(time.RFC3339Nano, p.StartTime)
	if err != nil {
		return hit, false
	}
	hit.StartTime = started.UTC()
	return hit, true
}
