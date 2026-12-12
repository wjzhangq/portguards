package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"time"

	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

// Limits of access_events (protocol.md 7.6, 9).
const maxAccessBatch = 1000

var accessKinds = map[string]bool{
	"blacklist_drop": true, "whitelist_miss": true, "whitelist_accept": true,
}

// accessBurst is how long a dropped=0 chunk still belongs to the previous
// chunk. It stays under half the stats interval, so the next report is a
// new interval, and long enough for the chunks of one report to arrive.
func accessBurst(intervalSecs int) time.Duration {
	d := time.Duration(intervalSecs) * time.Second / 2
	if d < 200*time.Millisecond {
		d = 200 * time.Millisecond
	}
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

// handleAccessEvents stores a batch. Invalid events are dropped. The message
// has no reply; a malformed batch is logged and discarded.
func (h *Hub) handleAccessEvents(c *Conn, env Envelope) {
	var b AccessEvents
	if err := json.Unmarshal(env.Data, &b); err != nil || len(b.Events) > maxAccessBatch || b.Dropped < 0 {
		slog.Warn("dropping access_events", "mac", c.hello.MAC, "count", len(b.Events), "err", err)
		return
	}
	now := h.now()
	evs := make([]store.AccessEvent, 0, len(b.Events))
	for _, e := range b.Events {
		se, ok := toAccessEvent(e, now)
		if !ok {
			slog.Warn("dropping invalid access event", "mac", c.hello.MAC, "port", e.Port, "kind", e.Kind)
			continue
		}
		evs = append(evs, se)
	}
	if len(evs) == 0 && b.Dropped == 0 {
		return
	}
	err := h.st.AddAccessEvents(context.Background(), c.clientID, evs, b.Dropped, now,
		accessBurst(h.opts.StatsInterval))
	if err != nil {
		slog.Error("store access events failed", "client_id", c.clientID, "err", err)
	}
}

func toAccessEvent(e AccessEvent, now time.Time) (store.AccessEvent, bool) {
	ip, mac, ok := accessSource(e)
	first, last, timesOK := accessTimes(e)
	if !ok || !timesOK || !accessKinds[e.Kind] || e.Port < 1 || e.Port > 65535 || e.Samples < 1 || e.SampleRate < 1 {
		return store.AccessEvent{}, false
	}
	return store.AccessEvent{Port: e.Port, Kind: e.Kind, IP: ip, MAC: mac, Samples: e.Samples,
		SampleRate: e.SampleRate, FirstSeen: first, LastSeen: last, ReceivedAt: now}, true
}

func accessSource(e AccessEvent) (string, string, bool) {
	ip, err := netip.ParseAddr(e.IP)
	if err != nil {
		return "", "", false
	}
	ip = ip.Unmap()
	if !ip.Is4() {
		return "", "", false
	}
	if e.MAC == "" {
		return ip.String(), "", true
	}
	mac, err := policy.NormalizeMAC(e.MAC)
	if err != nil {
		return "", "", false
	}
	return ip.String(), mac, true
}

func accessTimes(e AccessEvent) (time.Time, time.Time, bool) {
	first, err1 := time.Parse(time.RFC3339, e.FirstSeen)
	last, err2 := time.Parse(time.RFC3339, e.LastSeen)
	if err1 != nil || err2 != nil || last.Before(first) {
		return time.Time{}, time.Time{}, false
	}
	return first, last, true
}
