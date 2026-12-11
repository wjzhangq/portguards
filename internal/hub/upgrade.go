package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
)

const (
	upgradeTokenTTL   = time.Hour
	upgradeStaleAfter = 10 * time.Minute
)

var (
	ErrUpgradeUnsupported = errors.New("client does not support upgrade")
	ErrArchMismatch       = errors.New("arch does not match client")
	ErrSameVersion        = errors.New("target version is the same as current")
	ErrNotCancelable      = errors.New("upgrade is not cancellable")
	ErrPackageNotFound    = errors.New("upgrade package not found")
	ErrClientNotApproved  = errors.New("client is not approved")
)

// Upgrade queues an upgrade for an approved client. A ready session receives
// it immediately; an offline client receives it after the next successful sync.
func (h *Hub) Upgrade(ctx context.Context, clientID string, packageID int64, operator string) (*store.Upgrade, error) {
	return h.upgrade(ctx, clientID, packageID, operator, false)
}

// ForceUpgrade queues an upgrade even when the client has not reported arch,
// version, or capabilities.upgrade. The package arch is sent as chosen.
func (h *Hub) ForceUpgrade(ctx context.Context, clientID string, packageID int64, operator string) (*store.Upgrade, error) {
	return h.upgrade(ctx, clientID, packageID, operator, true)
}

func (h *Hub) upgrade(ctx context.Context, clientID string, packageID int64, operator string, force bool) (*store.Upgrade, error) {
	pkg, err := h.st.PackageByID(ctx, packageID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrPackageNotFound
	}
	if err != nil {
		return nil, err
	}
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return h.upgradeLocked(ctx, clientID, pkg, operator, force)
}

func (h *Hub) upgradeLocked(ctx context.Context, clientID string, pkg *store.UpgradePackage, operator string, force bool) (*store.Upgrade, error) {
	row, err := h.st.ClientByID(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if row.Approval != store.ApprovalApproved {
		return nil, ErrClientNotApproved
	}
	arch, caps, version := row.Arch, row.Capabilities, row.AgentVersion
	c := h.conn(clientID)
	if c != nil {
		arch, caps, version = c.hello.Arch, c.hello.Capabilities, c.hello.AgentVersion
	}
	if !force {
		if err := checkUpgradeTarget(arch, caps, version, pkg); err != nil {
			return nil, err
		}
	}
	now := h.now()
	up := &store.Upgrade{
		ID: store.NewUpgradeID(), ClientID: clientID, PackageID: pkg.ID,
		FromVersion: version, ToVersion: pkg.Version, Status: store.UpgradeQueued,
		Operator: operator, Forced: force, CreatedAt: now,
	}
	if err := h.st.CreateUpgrade(ctx, up); err != nil {
		return nil, fmt.Errorf("create upgrade: %w", err)
	}
	h.logUpgrade(ctx, up, "upgrade_request", store.UpgradeQueued, "", "", true)
	if c != nil && c.ready.Load() {
		if err := h.dispatchUpgradeLocked(ctx, c, up, pkg); err != nil {
			return nil, err
		}
	}
	return up, nil
}

// CancelUpgrade cancels a queued upgrade. A sent upgrade cannot be cancelled.
func (h *Hub) CancelUpgrade(ctx context.Context, id string, operator string) error {
	up, err := h.st.UpgradeByID(ctx, id)
	if err != nil {
		return err
	}
	unlock, err := h.lock(ctx, up.ClientID)
	if err != nil {
		return err
	}
	defer unlock()
	up, err = h.st.UpgradeByID(ctx, id)
	if err != nil {
		return err
	}
	if up.Status != store.UpgradeQueued {
		return ErrNotCancelable
	}
	if err := h.st.CancelUpgrade(ctx, id, h.now()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotCancelable
		}
		return fmt.Errorf("cancel upgrade: %w", err)
	}
	up.Operator = operator
	up.Status = store.UpgradeCanceled
	h.logUpgrade(ctx, up, "upgrade_cancel", store.UpgradeCanceled, "", "", true)
	return nil
}

// dispatchUpgradeLocked sends a queued upgrade. The client lock must be held.
// A rejected target fails the row. A write error leaves the row queued.
func (h *Hub) dispatchUpgradeLocked(ctx context.Context, c *Conn, up *store.Upgrade, pkg *store.UpgradePackage) error {
	if c == nil || !c.ready.Load() {
		return nil
	}
	if err := h.rejectIfNotForced(ctx, c, up, pkg); err != nil {
		return err
	}
	expiresAt := h.now().Add(upgradeTokenTTL)
	raw, err := h.st.CreateDownloadToken(ctx, up.ID, up.ClientID, expiresAt)
	if err != nil {
		return fmt.Errorf("create token: %w", err)
	}
	msg := UpgradeMsg{
		UpgradeID: up.ID, Version: pkg.Version, Arch: pkg.Arch, URL: downloadURL(c, raw),
		SHA256: pkg.SHA256, Size: pkg.Size, Operator: up.Operator,
		ExpiresAt: expiresAt.UTC().Format(time.RFC3339),
	}
	wait, err := c.startRequest("upgrade", msg)
	if err != nil {
		slog.Debug("upgrade send failed", "upgrade_id", up.ID, "err", err)
		return nil
	}
	now := h.now()
	if err := h.st.MarkUpgradeSent(ctx, up.ID, now); err != nil {
		slog.Error("mark upgrade sent failed", "upgrade_id", up.ID, "err", err)
		return nil
	}
	up.Status, up.SentAt = store.UpgradeSent, now
	go h.awaitUpgradeResult(c, up, wait)
	return nil
}

func downloadURL(c *Conn, rawToken string) string {
	scheme := "http"
	if c.tls {
		scheme = "https"
	}
	return scheme + "://" + c.host + "/download/upgrade/" + rawToken
}

// awaitUpgradeResult waits for upgrade_result. No reply leaves the upgrade sent
// until hello reconciliation or the sweeper.
func (h *Hub) awaitUpgradeResult(c *Conn, up *store.Upgrade, wait func() (Envelope, error)) {
	reply, err := wait()
	if err != nil {
		slog.Debug("no upgrade_result reply", "upgrade_id", up.ID, "err", err)
		return
	}
	if replyErrorCode(reply) == "unknown_type" {
		h.failUpgrade(up, "rejected", "client does not recognize upgrade")
		return
	}
	var result UpgradeResult
	if err := json.Unmarshal(reply.Data, &result); err != nil {
		slog.Debug("malformed upgrade_result", "upgrade_id", up.ID, "err", err)
		return
	}
	if result.UpgradeID != "" && result.UpgradeID != up.ID {
		slog.Debug("upgrade_result id mismatch", "upgrade_id", up.ID, "got", result.UpgradeID)
		return
	}
	if err := h.applyUpgradeResult(context.Background(), up, result); err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("apply upgrade result failed", "upgrade_id", up.ID, "err", err)
	}
}

// maybeDispatchUpgrade delivers a queued upgrade after sync_result ok.
func (h *Hub) maybeDispatchUpgrade(c *Conn) {
	if c == nil || !c.ready.Load() {
		return
	}
	ctx := context.Background()
	unlock, err := h.lock(ctx, c.clientID)
	if err != nil {
		return
	}
	defer unlock()
	if !c.ready.Load() {
		return
	}
	up, err := h.st.ActiveUpgrade(ctx, c.clientID)
	if err != nil || up == nil || up.Status != store.UpgradeQueued {
		return
	}
	pkg, err := h.st.PackageByID(ctx, up.PackageID)
	if err != nil {
		slog.Error("upgrade package not found", "client_id", c.clientID, "package_id", up.PackageID, "err", err)
		return
	}
	if err := h.dispatchUpgradeLocked(ctx, c, up, pkg); err != nil {
		slog.Error("dispatch queued upgrade failed", "client_id", c.clientID, "upgrade_id", up.ID, "err", err)
	}
}

// applyUpgradeResult records acceptance or failure. ok means the client is
// restarting; success is confirmed later by hello.last_upgrade.
func (h *Hub) applyUpgradeResult(ctx context.Context, up *store.Upgrade, result UpgradeResult) error {
	now := h.now()
	if result.OK {
		stage := result.Stage
		if stage == "" {
			stage = "restarting"
		}
		if err := h.st.MarkUpgradeRestarting(ctx, up.ID, stage, now); err != nil {
			return fmt.Errorf("mark restarting: %w", err)
		}
		h.logUpgrade(ctx, up, "upgrade_result", store.UpgradeRestarting, stage, "", true)
		return nil
	}
	stage, msg := failedUpgrade(result)
	return h.finishUpgrade(ctx, up, store.UpgradeFailed, stage, msg, false)
}

func failedUpgrade(result UpgradeResult) (string, string) {
	stage := result.Stage
	if stage == "" {
		stage = "failed"
	}
	if result.Error == nil {
		return stage, ""
	}
	if result.Error.Code == "download_rolled_back" {
		stage = "rolled_back"
	}
	return stage, result.Error.Message
}

// handleUpgradeEvent notes a shutdown caused by an upgrade. Events are not
// answered (protocol.md 7.3) and do not by themselves mark success.
func (h *Hub) handleUpgradeEvent(c *Conn, env Envelope) {
	var ev struct {
		Event  string `json:"event"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(env.Data, &ev) != nil || ev.Event != "shutdown" || ev.Reason != "upgrade" {
		return
	}
	ctx := context.Background()
	up, err := h.st.ActiveUpgrade(ctx, c.clientID)
	if err != nil || up == nil || up.ClientID != c.clientID || up.Status != store.UpgradeSent {
		return
	}
	if err := h.st.MarkUpgradeRestarting(ctx, up.ID, "restarting", h.now()); err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("mark restarting from shutdown failed", "upgrade_id", up.ID, "err", err)
	}
}

// reconcileUpgrade confirms or rolls back an in-progress upgrade from hello.
// Returns true when the row changed.
func (h *Hub) reconcileUpgrade(ctx context.Context, c *Conn, lastUp *LastUpgrade) (bool, error) {
	if lastUp == nil || lastUp.UpgradeID == "" {
		return false, nil
	}
	up, err := h.st.UpgradeByID(ctx, lastUp.UpgradeID)
	if err != nil || up == nil || up.ClientID != c.clientID || !upgradeInProgress(up.Status) {
		return false, nil
	}
	if lastUp.FromVersion != up.FromVersion || lastUp.ToVersion != up.ToVersion {
		return false, nil
	}
	if c.hello.AgentVersion == up.ToVersion {
		return true, h.finishUpgrade(ctx, up, store.UpgradeSucceeded, "complete", "", true)
	}
	if c.hello.AgentVersion == up.FromVersion {
		return true, h.finishUpgrade(ctx, up, store.UpgradeFailed, "rolled_back", "client rebooted to original version", false)
	}
	return false, nil
}

func upgradeInProgress(status string) bool {
	return status == store.UpgradeQueued || status == store.UpgradeSent || status == store.UpgradeRestarting
}

func (h *Hub) finishUpgrade(ctx context.Context, up *store.Upgrade, status, stage, errMsg string, ok bool) error {
	if err := h.st.FinishUpgrade(ctx, up.ID, status, stage, errMsg, h.now()); err != nil {
		return fmt.Errorf("finish upgrade: %w", err)
	}
	h.logUpgrade(ctx, up, "upgrade_result", status, stage, errMsg, ok)
	return nil
}

func (h *Hub) logUpgrade(ctx context.Context, up *store.Upgrade, action, status, stage, errMsg string, ok bool) {
	detail := map[string]string{
		"upgrade_id": up.ID, "from_version": up.FromVersion, "to_version": up.ToVersion,
		"arch": h.packageArch(ctx, up.PackageID), "status": status, "stage": stage,
		"force": strconv.FormatBool(up.Forced),
	}
	if errMsg != "" {
		detail["error"] = errMsg
	}
	h.audit.Log(ctx, audit.Entry{Actor: up.Operator, ClientID: up.ClientID, Action: action, Detail: detail, OK: ok})
}

func (h *Hub) packageArch(ctx context.Context, id int64) string {
	pkg, err := h.st.PackageByID(ctx, id)
	if err != nil {
		return ""
	}
	return pkg.Arch
}

func (h *Hub) rejectIfNotForced(ctx context.Context, c *Conn, up *store.Upgrade, pkg *store.UpgradePackage) error {
	if up.Forced {
		return nil
	}
	err := checkUpgradeTarget(c.hello.Arch, c.hello.Capabilities, c.hello.AgentVersion, pkg)
	if err == nil {
		return nil
	}
	if ferr := h.finishUpgrade(ctx, up, store.UpgradeFailed, "rejected", err.Error(), false); ferr != nil {
		return ferr
	}
	return err
}

func (h *Hub) failUpgrade(up *store.Upgrade, stage, msg string) {
	err := h.finishUpgrade(context.Background(), up, store.UpgradeFailed, stage, msg, false)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("finish upgrade failed", "upgrade_id", up.ID, "err", err)
	}
}

func replyErrorCode(reply Envelope) string {
	var body struct {
		Code  string    `json:"code"`
		Error *ErrorObj `json:"error"`
	}
	if json.Unmarshal(reply.Data, &body) != nil {
		return ""
	}
	if body.Error != nil && body.Error.Code != "" {
		return body.Error.Code
	}
	return body.Code
}

func checkUpgradeTarget(arch string, caps json.RawMessage, version string, pkg *store.UpgradePackage) error {
	if !supportsUpgrade(arch, caps) {
		return ErrUpgradeUnsupported
	}
	if pkg.Arch != arch {
		return fmt.Errorf("%w: client has %q, package has %q", ErrArchMismatch, arch, pkg.Arch)
	}
	if pkg.Version == version {
		return fmt.Errorf("%w: client is already on %s", ErrSameVersion, pkg.Version)
	}
	return nil
}

func supportsUpgrade(arch string, caps json.RawMessage) bool {
	if arch != "amd64" && arch != "arm64" {
		return false
	}
	on := upgradeCapability(caps)
	return on != nil && *on
}

// ExpireStaleUpgrades marks sent or restarting upgrades with no result as unknown.
func (h *Hub) ExpireStaleUpgrades(ctx context.Context) ([]store.Upgrade, error) {
	now := h.now()
	return h.st.ExpireStaleUpgrades(ctx, now.Add(-upgradeStaleAfter), now)
}

// RunUpgradeSweeper marks stale upgrades unknown once a minute until ctx ends.
func (h *Hub) RunUpgradeSweeper(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.sweepUpgrades(ctx)
		}
	}
}

func (h *Hub) sweepUpgrades(ctx context.Context) {
	upgrades, err := h.ExpireStaleUpgrades(ctx)
	if err != nil {
		slog.Error("expire stale upgrades failed", "err", err)
		return
	}
	for _, up := range upgrades {
		slog.Info("upgrade marked unknown", "upgrade_id", up.ID, "client_id", up.ClientID)
		h.logUpgrade(ctx, &up, "upgrade_result", store.UpgradeUnknown, up.Stage, "no result from client", false)
	}
}
