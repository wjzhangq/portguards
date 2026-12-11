package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

// handleUpgradeEvent applies an upgrade event. Events are not answered
// (protocol.md 7.3). Success is only upgrade_succeeded.
func (h *Hub) handleUpgradeEvent(c *Conn, env Envelope) {
	var ev upgradeEvent
	if json.Unmarshal(env.Data, &ev) != nil || ev.Event == "" {
		return
	}
	switch ev.Event {
	case "shutdown":
		if ev.Reason == "upgrade" {
			h.noteUpgradeShutdown(c, ev)
		}
	case "upgrade_progress":
		h.noteUpgradeProgress(c, ev)
	case "upgrade_succeeded":
		h.noteUpgradeTerminal(c, ev, store.UpgradeSucceeded, true)
	case "upgrade_failed", "upgrade_rolled_back":
		h.noteUpgradeTerminal(c, ev, store.UpgradeFailed, false)
	}
}

func (h *Hub) noteUpgradeShutdown(c *Conn, ev upgradeEvent) {
	ctx := context.Background()
	up := h.upgradeForEvent(ctx, c.clientID, ev)
	if up == nil {
		return
	}
	now := h.now()
	err := h.st.MarkUpgradeRestarting(ctx, up.ID, "restarting", now)
	if errors.Is(err, store.ErrNotFound) {
		return
	}
	if err != nil {
		slog.Error("mark restarting from shutdown failed", "upgrade_id", up.ID, "err", err)
		return
	}
	h.touchUpgrade(ctx, up.ID, now)
}

func (h *Hub) noteUpgradeProgress(c *Conn, ev upgradeEvent) {
	ctx := context.Background()
	up := h.upgradeForEvent(ctx, c.clientID, ev)
	if up == nil || ev.Stage == "" {
		return
	}
	now := h.now()
	if up.Status == store.UpgradeSent {
		h.acceptFromProgress(ctx, up.ID, now)
	}
	if err := h.st.UpdateUpgradeStage(ctx, up.ID, ev.Stage); err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("update upgrade stage failed", "upgrade_id", up.ID, "err", err)
	}
	h.touchUpgrade(ctx, up.ID, now)
}

func (h *Hub) acceptFromProgress(ctx context.Context, id string, now time.Time) {
	err := h.st.MarkUpgradeAccepted(ctx, id, now)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("mark accepted from progress failed", "upgrade_id", id, "err", err)
	}
}

func (h *Hub) noteUpgradeTerminal(c *Conn, ev upgradeEvent, status string, ok bool) {
	ctx := context.Background()
	up := h.upgradeForEvent(ctx, c.clientID, ev)
	if up == nil {
		return
	}
	stage := ev.Stage
	if status == store.UpgradeSucceeded && stage == "" {
		stage = "succeeded"
	}
	err := h.finishUpgrade(ctx, up, status, stage, ev.Error, ok)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("finish upgrade from event failed", "upgrade_id", up.ID, "err", err)
	}
}

func (h *Hub) upgradeForEvent(ctx context.Context, clientID string, ev upgradeEvent) *store.Upgrade {
	var (
		up  *store.Upgrade
		err error
	)
	if ev.UpgradeID != "" {
		up, err = h.st.UpgradeByID(ctx, ev.UpgradeID)
	} else {
		up, err = h.st.ActiveUpgrade(ctx, clientID)
	}
	if err != nil || up == nil || up.ClientID != clientID {
		return nil
	}
	return up
}

func (h *Hub) touchUpgrade(ctx context.Context, id string, now time.Time) {
	if err := h.st.TouchUpgrade(ctx, id, now); err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("touch upgrade failed", "upgrade_id", id, "err", err)
	}
}
