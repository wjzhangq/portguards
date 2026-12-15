package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

const (
	maxSampleBatch  = 1000
	maxSessionPorts = 4096
	maxEgressDports = 20
)

// handleSampleEvents stores a samples_events batch. Invalid rows are dropped.
// The message has no reply.
func (h *Hub) handleSampleEvents(c *Conn, env Envelope) {
	var b SamplesEvents
	if err := json.Unmarshal(env.Data, &b); err != nil || len(b.Events) > maxSampleBatch || b.Dropped < 0 {
		slog.Warn("dropping samples_events", "mac", c.hello.MAC, "count", len(b.Events), "err", err)
		return
	}
	now := h.now()
	evs := make([]store.SampleEvent, 0, len(b.Events))
	for _, e := range b.Events {
		se, ok := toSampleEvent(e, now)
		if !ok {
			slog.Warn("dropping invalid sample event", "mac", c.hello.MAC, "port", e.Port)
			continue
		}
		evs = append(evs, se)
	}
	if len(evs) == 0 && b.Dropped == 0 {
		return
	}
	err := h.st.AddSampleEvents(context.Background(), c.clientID, evs, b.Dropped, now, accessBurst(h.opts.StatsInterval))
	if err != nil {
		slog.Error("store sample events failed", "client_id", c.clientID, "err", err)
	}
}

func toSampleEvent(e SampleEvent, now time.Time) (store.SampleEvent, bool) {
	ip, mac, ok := accessSource(AccessEvent{IP: e.IP, MAC: e.MAC})
	first, last, timesOK := accessTimes(AccessEvent{FirstSeen: e.FirstSeen, LastSeen: e.LastSeen})
	if !ok || !timesOK || e.Port < 1 || e.Port > 65535 || e.Count < 0 || e.Blacklisted < 0 {
		return store.SampleEvent{}, false
	}
	return store.SampleEvent{Port: e.Port, IP: ip, MAC: mac, Count: e.Count, Blacklisted: e.Blacklisted,
		FirstSeen: first, LastSeen: last, ReceivedAt: now}, true
}

// handleSessions replaces the latest inbound session snapshot.
func (h *Hub) handleSessions(c *Conn, env Envelope) {
	var raw struct {
		Ports json.RawMessage `json:"ports"`
	}
	if err := json.Unmarshal(env.Data, &raw); err != nil || len(raw.Ports) == 0 || raw.Ports[0] != '[' {
		slog.Warn("dropping sessions_report", "mac", c.hello.MAC, "err", err)
		return
	}
	var rows []SessionPort
	if err := json.Unmarshal(raw.Ports, &rows); err != nil || len(rows) > maxSessionPorts {
		slog.Warn("dropping sessions_report", "mac", c.hello.MAC, "count", len(rows), "err", err)
		return
	}
	err := h.st.ReplaceSessions(context.Background(), c.clientID, cleanSessions(rows), h.now())
	if err != nil {
		slog.Error("store sessions failed", "client_id", c.clientID, "err", err)
	}
}

func cleanSessions(in []SessionPort) []store.SessionPort {
	by := map[int]store.SessionPort{}
	order := make([]int, 0, len(in))
	for _, row := range in {
		if row.Port < 1 || row.Port > 65535 || row.TCPEstablished < 0 || row.UDP < 0 || row.Sources < 0 {
			continue
		}
		if _, ok := by[row.Port]; !ok {
			order = append(order, row.Port)
		}
		by[row.Port] = store.SessionPort{Port: row.Port, TCPEstablished: row.TCPEstablished, UDP: row.UDP, Sources: row.Sources}
	}
	out := make([]store.SessionPort, 0, len(order))
	for _, port := range order {
		out = append(out, by[port])
	}
	return out
}

// handleEgressSummary stores the latest outbound counter snapshot.
func (h *Hub) handleEgressSummary(c *Conn, env Envelope) {
	var b EgressSummary
	if err := json.Unmarshal(env.Data, &b); err != nil || !egressCountsOK(b) {
		slog.Warn("dropping egress_summary", "mac", c.hello.MAC, "err", err)
		return
	}
	sum := store.EgressSummary{IntervalSecs: int(b.IntervalSecs), NewTCP: b.NewTCP, NewUDP: b.NewUDP,
		Established: b.Established, ByDPort: cleanDports(b.ByDPort), ReportedAt: h.now()}
	if err := h.st.SaveEgressSummary(context.Background(), c.clientID, sum); err != nil {
		slog.Error("store egress summary failed", "client_id", c.clientID, "err", err)
	}
}

func egressCountsOK(b EgressSummary) bool {
	return b.IntervalSecs >= 0 && b.NewTCP >= 0 && b.NewUDP >= 0 && b.Established >= 0
}

func cleanDports(in []EgressDport) []store.EgressDport {
	out := make([]store.EgressDport, 0, len(in))
	for _, row := range in {
		if row.DPort < 1 || row.DPort > 65535 || row.NewTCP < 0 || row.NewUDP < 0 || row.Established < 0 {
			continue
		}
		out = append(out, store.EgressDport{DPort: row.DPort, NewTCP: row.NewTCP, NewUDP: row.NewUDP, Established: row.Established})
		if len(out) == maxEgressDports {
			break
		}
	}
	return out
}

// handleSamplingHealth stores the latest NFLOG health report.
func (h *Hub) handleSamplingHealth(c *Conn, env Envelope) {
	var b SamplingHealth
	if err := json.Unmarshal(env.Data, &b); err != nil || !healthOK(b) {
		slog.Warn("dropping sampling_health", "mac", c.hello.MAC, "err", err)
		return
	}
	row := store.SamplingHealth{Available: b.Available, NflogGroup: b.NflogGroup, AccessRate: b.AccessRate,
		AccessEventsEnabled: b.AccessEventsEnabled, Overruns: b.Overruns, ReportedAt: h.now()}
	if err := h.st.SaveSamplingHealth(context.Background(), c.clientID, row); err != nil {
		slog.Error("store sampling health failed", "client_id", c.clientID, "err", err)
	}
}

func healthOK(b SamplingHealth) bool {
	if b.AccessRate < 0 || b.Overruns < 0 {
		return false
	}
	return b.NflogGroup == nil || (*b.NflogGroup >= 0 && *b.NflogGroup <= 65535)
}
