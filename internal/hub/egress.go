package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

// Limits of egress_events (protocol.md 7.7, 9).
const (
	maxEgressBatch  = 1000
	maxAlertProcs   = 16
	maxProcCmdBytes = 512
	maxContainerLen = 64
)

// handleEgressEvents stores a batch. Invalid alerts are dropped. The message
// has no reply; a malformed batch is logged and discarded.
func (h *Hub) handleEgressEvents(c *Conn, env Envelope) {
	var b EgressEvents
	if err := json.Unmarshal(env.Data, &b); err != nil || len(b.Events) > maxEgressBatch || b.Dropped < 0 {
		slog.Warn("dropping egress_events", "mac", c.hello.MAC, "count", len(b.Events), "err", err)
		return
	}
	now := h.now()
	evs := make([]store.EgressEvent, 0, len(b.Events))
	for _, e := range b.Events {
		se, ok := toEgressEvent(e, now)
		if !ok {
			slog.Warn("dropping invalid egress event", "mac", c.hello.MAC, "kind", e.Kind, "dst", e.Dst)
			continue
		}
		evs = append(evs, se)
	}
	if len(evs) == 0 && b.Dropped == 0 {
		return
	}
	err := h.st.AddEgressEvents(context.Background(), c.clientID, evs, b.Dropped, now, accessBurst(h.opts.StatsInterval))
	if err != nil {
		slog.Error("store egress events failed", "client_id", c.clientID, "err", err)
	}
}

func toEgressEvent(e EgressEvent, now time.Time) (store.EgressEvent, bool) {
	at, err := time.Parse(time.RFC3339, e.TS)
	ip, ipErr := netip.ParseAddr(e.Dst)
	if err != nil || ipErr != nil || e.Seq < 1 {
		return store.EgressEvent{}, false
	}
	ip = ip.Unmap()
	if !ip.Is4() || e.DPort < 1 || e.DPort > 65535 {
		return store.EgressEvent{}, false
	}
	out := store.EgressEvent{Seq: e.Seq, Kind: e.Kind, Dst: ip.String(), DPort: e.DPort, At: at, ReceivedAt: now}
	switch e.Kind {
	case "ssh_brute_force":
		if e.Count < 1 || e.DPort != 22 {
			return store.EgressEvent{}, false
		}
		out.Count = e.Count
	case "long_conn":
		if e.Duration < 1 {
			return store.EgressEvent{}, false
		}
		out.Duration = e.Duration
		out.Procs = acceptProcs(e.Procs)
	default:
		return store.EgressEvent{}, false
	}
	return out, true
}

func acceptProcs(in []EgressProc) []store.EgressProc {
	if len(in) > maxAlertProcs {
		in = in[:maxAlertProcs]
	}
	out := make([]store.EgressProc, 0, len(in))
	for _, p := range in {
		if !validProc(p) {
			continue
		}
		out = append(out, store.EgressProc{PID: p.PID, PPID: p.PPID, Name: p.Name, Cmdline: p.Cmdline, Container: p.Container})
	}
	return out
}

func validProc(p EgressProc) bool {
	return p.PID >= 1 && p.PPID >= 0 && p.Name != "" && len(p.Name) <= maxProcNameBytes &&
		len(p.Cmdline) <= maxProcCmdBytes && len(p.Container) <= maxContainerLen
}
