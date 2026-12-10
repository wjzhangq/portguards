package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/netip"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

// Limits of ssh_events (protocol.md 7.5, 9).
const (
	maxSSHBatch       = 500
	maxSSHUser        = 64
	maxSSHFingerprint = 128
)

var (
	sshMethods = map[string]bool{"password": true, "publickey": true, "keyboard-interactive": true,
		"gssapi-with-mic": true, "none": true, "unknown": true}
	sshReasons = map[string]bool{"invalid_user": true, "bad_password": true, "bad_key": true, "other": true}
)

// handleSSHEvents stores a batch of SSH login events and acknowledges the
// highest seq in it. Invalid events are dropped but still acknowledged, so
// the client does not resend them forever.
func (h *Hub) handleSSHEvents(c *Conn, env Envelope) {
	var b SSHEvents
	if err := json.Unmarshal(env.Data, &b); err != nil || len(b.Events) > maxSSHBatch || b.Dropped < 0 {
		c.send("error", env.ID, map[string]any{"error": ErrorObj{Code: "invalid_argument",
			Message: "malformed ssh_events or more than 500 events"}})
		return
	}
	now := h.now()
	var acked int64
	evs := make([]store.SSHEvent, 0, len(b.Events))
	for _, e := range b.Events {
		acked = max(acked, e.Seq)
		se, ok := toStoreEvent(e, now)
		if !ok {
			slog.Warn("dropping invalid ssh event", "mac", c.hello.MAC, "seq", e.Seq)
			continue
		}
		evs = append(evs, se)
	}
	if err := h.st.AddSSHEvents(context.Background(), c.clientID, evs, acked, b.Dropped); err != nil {
		slog.Error("store ssh events failed", "client_id", c.clientID, "err", err)
		return // no ack: the client resends after reconnecting
	}
	c.send("ssh_ack", env.ID, SSHAck{AckedSeq: acked})
}

func toStoreEvent(e SSHEvent, now time.Time) (store.SSHEvent, bool) {
	at, err := time.Parse(time.RFC3339, e.At)
	ip, ipErr := netip.ParseAddr(e.SrcIP)
	switch {
	case e.Seq <= 0, err != nil, ipErr != nil,
		e.Result != "success" && e.Result != "failure",
		len(e.User) > maxSSHUser, len(e.KeyFingerprint) > maxSSHFingerprint,
		e.SrcPort < 0 || e.SrcPort > 65535, e.SSHDPid < 0,
		!sshMethods[e.Method],
		e.Result == "failure" && !sshReasons[e.Reason],
		e.Result == "success" && e.Reason != "":
		return store.SSHEvent{}, false
	}
	return store.SSHEvent{Seq: e.Seq, At: at, Result: e.Result, User: e.User, SrcIP: ip.Unmap().String(),
		SrcPort: e.SrcPort, Method: e.Method, KeyFingerprint: e.KeyFingerprint, Reason: e.Reason,
		SSHDPid: e.SSHDPid, ReceivedAt: now}, true
}
