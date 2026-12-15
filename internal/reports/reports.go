package reports

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

// RuleHit is a whitelist rule that admitted new connections since the last report.
type RuleHit struct {
	Port    int           `json:"port"`
	Kind    string        `json:"kind"`
	Target  policy.Target `json:"target"`
	LastHit time.Time     `json:"last_hit"`
}

type statsReport struct {
	BootID string `json:"boot_id"`
	Stats  []struct {
		Port        int   `json:"port"`
		Allowed     int64 `json:"allowed"`
		Dropped     int64 `json:"dropped"`
		Blacklisted int64 `json:"blacklisted"`
	} `json:"stats"`
	RuleHits []RuleHit `json:"rule_hits"`
}

type event struct {
	Event       string          `json:"event"`
	Reason      string          `json:"reason"`
	Error       string          `json:"error"`
	NflogGroup  *int            `json:"nflog_group"`
	Interfaces  json.RawMessage `json:"interfaces"`
	GatewayMACs json.RawMessage `json:"gateway_macs"`
	DockerNets  json.RawMessage `json:"docker_nets"`
}

// Handler persists stats_report and event messages.
type Handler struct {
	st  *store.Store
	al  *audit.Logger
	now func() time.Time
	// OnRuleHits receives rule hits for self-service renewal.
	OnRuleHits func(clientID string, hits []RuleHit)
}

func New(st *store.Store, al *audit.Logger) *Handler {
	return &Handler{st: st, al: al, now: time.Now}
}

// Hook adapts the handler to hub.OnReport.
func (h *Handler) Hook(c *hub.Conn, env hub.Envelope) {
	if c.ClientID() == "" || env.Type == "ports_report" {
		return
	}
	if reason := h.Process(context.Background(), c.ClientID(), env.Type, env.Data); reason != "" {
		c.SetOfflineReason(reason)
	}
}

// Process handles one report. It returns a non-empty offline reason when the
// client announced a shutdown.
func (h *Handler) Process(ctx context.Context, clientID, typ string, data json.RawMessage) string {
	switch typ {
	case "stats_report":
		h.stats(ctx, clientID, data)
	case "event":
		return h.event(ctx, clientID, data)
	}
	return ""
}

func (h *Handler) stats(ctx context.Context, clientID string, data json.RawMessage) {
	var r statsReport
	if err := json.Unmarshal(data, &r); err != nil {
		slog.Warn("invalid stats_report", "client_id", clientID, "err", err)
		return
	}
	now := h.now()
	rows := make([]store.StatRow, 0, len(r.Stats))
	for _, s := range r.Stats {
		if s.Port < 1 || s.Port > 65535 {
			continue
		}
		rows = append(rows, store.StatRow{ClientID: clientID, Port: s.Port, TS: now, BootID: r.BootID,
			Allowed: s.Allowed, Dropped: s.Dropped, Blacklisted: s.Blacklisted})
	}
	if err := h.st.InsertStats(ctx, rows); err != nil {
		slog.Error("insert stats failed", "client_id", clientID, "err", err)
	}
	if len(r.RuleHits) == 0 || h.OnRuleHits == nil {
		return
	}
	hits := make([]RuleHit, 0, len(r.RuleHits))
	for _, rh := range r.RuleHits {
		t, err := rh.Target.Normalize()
		if err != nil || rh.Kind != "whitelist" {
			continue
		}
		rh.Target = t
		hits = append(hits, rh)
	}
	h.OnRuleHits(clientID, hits)
}

func (h *Handler) event(ctx context.Context, clientID string, data json.RawMessage) string {
	var ev event
	if err := json.Unmarshal(data, &ev); err != nil {
		slog.Warn("invalid event", "client_id", clientID, "err", err)
		return ""
	}
	if ev.Event == "sampling_unavailable" || ev.Event == "sampling_available" {
		f, ok := h.samplingCaps(ctx, clientID, ev)
		if !ok {
			return ""
		}
		return h.finishEvent(ctx, clientID, data, ev, f, "")
	}
	f, offline, known := h.applyEvent(ctx, clientID, ev)
	if !known {
		slog.Warn("unknown event", "client_id", clientID, "event", ev.Event)
		return ""
	}
	return h.finishEvent(ctx, clientID, data, ev, f, offline)
}

func (h *Handler) samplingCaps(ctx context.Context, clientID string, ev event) (store.Fields, bool) {
	c, err := h.st.ClientByID(ctx, clientID)
	if err != nil {
		return nil, false
	}
	caps := map[string]any{}
	_ = json.Unmarshal(c.Capabilities, &caps)
	if ev.Event == "sampling_available" {
		caps["sampling"] = true
		delete(caps, "sampling_unavailable")
	} else {
		caps["sampling"] = false
		caps["sampling_unavailable"] = ev.Reason
	}
	b, _ := json.Marshal(caps)
	return store.Fields{"capabilities": json.RawMessage(b)}, true
}

func (h *Handler) applyEvent(ctx context.Context, clientID string, ev event) (store.Fields, string, bool) {
	f := store.Fields{}
	switch ev.Event {
	case "apply_failed":
		f["alert"] = ev.Error
	case "interfaces_changed":
		if len(ev.Interfaces) > 0 && json.Valid(ev.Interfaces) {
			f["interfaces"] = ev.Interfaces
		}
	case "topology_changed":
		h.saveTopology(ctx, clientID, ev)
	case "shutdown":
		offline := "shutdown"
		if ev.Reason != "" {
			offline += ": " + ev.Reason
		}
		f["offline_reason"] = offline
		return f, offline, true
	default:
		return nil, "", false
	}
	return f, "", true
}

func (h *Handler) saveTopology(ctx context.Context, clientID string, ev event) {
	if err := h.st.ApplyTopology(ctx, clientID, ev.GatewayMACs, ev.DockerNets, h.now()); err != nil {
		slog.Error("save topology failed", "client_id", clientID, "err", err)
	}
}

func (h *Handler) finishEvent(ctx context.Context, clientID string, data json.RawMessage, ev event, f store.Fields, offline string) string {
	if len(f) > 0 {
		if err := h.st.UpdateClientFields(ctx, clientID, f); err != nil {
			slog.Error("apply event failed", "client_id", clientID, "event", ev.Event, "err", err)
		}
	}
	if ev.Event != "interfaces_changed" && ev.Event != "topology_changed" {
		h.al.Log(ctx, audit.Entry{Actor: audit.System, ClientID: clientID, Action: "event_" + ev.Event,
			Detail: json.RawMessage(data), OK: ev.Event != "apply_failed"})
	}
	return offline
}

// Purge deletes stats older than retention.
func (h *Handler) Purge(ctx context.Context, retention time.Duration) {
	n, err := h.st.PurgeStats(ctx, h.now().Add(-retention))
	if err != nil {
		slog.Error("purge stats failed", "err", err)
		return
	}
	if n > 0 {
		slog.Info("purged old stats", "rows", n)
	}
}

// PurgeSSH deletes SSH login events received before retention.
func (h *Handler) PurgeSSH(ctx context.Context, retention time.Duration) {
	n, err := h.st.PurgeSSHEvents(ctx, h.now().Add(-retention))
	if err != nil {
		slog.Error("purge ssh events failed", "err", err)
		return
	}
	if n > 0 {
		slog.Info("purged old ssh events", "rows", n)
	}
}

// PurgeAccess deletes sampled access events and sample deltas received before retention.
func (h *Handler) PurgeAccess(ctx context.Context, retention time.Duration) {
	before := h.now().Add(-retention)
	n, err := h.st.PurgeAccessEvents(ctx, before)
	if err != nil {
		slog.Error("purge access events failed", "err", err)
	} else if n > 0 {
		slog.Info("purged old access events", "rows", n)
	}
	n, err = h.st.PurgeSampleEvents(ctx, before)
	if err != nil {
		slog.Error("purge sample events failed", "err", err)
		return
	}
	if n > 0 {
		slog.Info("purged old sample events", "rows", n)
	}
}

// PurgeEgress deletes outbound anomaly alerts received before retention.
func (h *Handler) PurgeEgress(ctx context.Context, retention time.Duration) {
	n, err := h.st.PurgeEgressEvents(ctx, h.now().Add(-retention))
	if err != nil {
		slog.Error("purge egress events failed", "err", err)
		return
	}
	if n > 0 {
		slog.Info("purged old egress events", "rows", n)
	}
}

// RunPurger purges stats, SSH events, access events and outbound alerts hourly until ctx is done.
func (h *Handler) RunPurger(ctx context.Context, statsRetention, sshRetention, accessRetention, egressRetention time.Duration) {
	purge := func() {
		h.Purge(ctx, statsRetention)
		h.PurgeSSH(ctx, sshRetention)
		h.PurgeAccess(ctx, accessRetention)
		h.PurgeEgress(ctx, egressRetention)
	}
	purge()
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			purge()
		}
	}
}
