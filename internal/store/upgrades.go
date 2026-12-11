package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/token"
)

// maxUpgradeDownloads is the download limit for one token (protocol.md 8.6).
const maxUpgradeDownloads = 3

// Upgrade statuses.
const (
	UpgradeQueued     = "queued"
	UpgradeSent       = "sent"
	UpgradeAccepted   = "accepted"
	UpgradeRestarting = "restarting"
	UpgradeSucceeded  = "succeeded"
	UpgradeFailed     = "failed"
	UpgradeUnknown    = "unknown"
	UpgradeCanceled   = "canceled"
)

// Status lists interpolated into SQL. They are fixed tokens, not user input.
const (
	upgradeActiveList = `'queued', 'sent', 'accepted', 'restarting'`
	upgradeFinishList = `'queued', 'sent', 'accepted', 'restarting', 'unknown'`
	upgradeStageList  = `'sent', 'accepted', 'restarting'`
	upgradeAckList    = `'queued', 'sent'`
)

// UpgradePackage represents an uploaded upgrade package.
type UpgradePackage struct {
	ID         int64     `json:"id"`
	Version    string    `json:"version"`
	Arch       string    `json:"arch"`
	SHA256     string    `json:"sha256"`
	Size       int64     `json:"size"`
	Filename   string    `json:"filename"`
	UploadedBy string    `json:"uploaded_by"`
	CreatedAt  time.Time `json:"created_at"`
}

// Upgrade represents an in-progress or completed upgrade.
type Upgrade struct {
	ID          string    `json:"id"`
	ClientID    string    `json:"client_id"`
	PackageID   int64     `json:"package_id"`
	FromVersion string    `json:"from_version"`
	ToVersion   string    `json:"to_version"`
	Status      string    `json:"status"`
	Stage       string    `json:"stage"`
	Error       string    `json:"error"`
	Operator    string    `json:"operator"`
	Forced      bool      `json:"forced"`
	CreatedAt   time.Time `json:"created_at"`
	SentAt      time.Time `json:"sent_at"`
	FinishedAt  time.Time `json:"finished_at"`
}

const upgradeCols = `id, client_id, package_id, from_version, to_version, status, stage, error, operator, created_at, sent_at, finished_at, forced`

// CreatePackage stores a new upgrade package.
func (s *Store) CreatePackage(ctx context.Context, pkg *UpgradePackage) error {
	if pkg.CreatedAt.IsZero() {
		pkg.CreatedAt = time.Now().Truncate(time.Second)
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO upgrade_packages (version, arch, sha256, size, filename, uploaded_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, pkg.Version, pkg.Arch, pkg.SHA256, pkg.Size, pkg.Filename, pkg.UploadedBy, pkg.CreatedAt.Unix())
	if err != nil {
		return mapErr(err)
	}
	pkg.ID, err = res.LastInsertId()
	return err
}

// ListPackages returns all upgrade packages, sorted by creation time descending.
func (s *Store) ListPackages(ctx context.Context) ([]UpgradePackage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, version, arch, sha256, size, filename, uploaded_by, created_at
		FROM upgrade_packages ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanUpgradePackages(rows)
}

// PackageByID returns the package with the given ID.
func (s *Store) PackageByID(ctx context.Context, id int64) (*UpgradePackage, error) {
	return scanUpgradePackage(s.DB.QueryRowContext(ctx, `SELECT id, version, arch, sha256, size, filename, uploaded_by, created_at
		FROM upgrade_packages WHERE id=?`, id))
}

// PackageByVersionArch returns the package with the given version and arch.
func (s *Store) PackageByVersionArch(ctx context.Context, version, arch string) (*UpgradePackage, error) {
	return scanUpgradePackage(s.DB.QueryRowContext(ctx, `SELECT id, version, arch, sha256, size, filename, uploaded_by, created_at
		FROM upgrade_packages WHERE version=? AND arch=?`, version, arch))
}

// DeletePackage removes an upgrade package.
// Returns ErrConflict if any upgrade (active or historical) references it,
// since upgrades.package_id is a foreign key.
func (s *Store) DeletePackage(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete package: %w", err)
	}
	defer tx.Rollback()
	var used bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM upgrades WHERE package_id=?)`, id).Scan(&used); err != nil {
		return fmt.Errorf("check package references: %w", err)
	}
	if used {
		return ErrConflict
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM upgrade_packages WHERE id=?`, id)
	if err := affected(res, err); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateUpgrade creates a new upgrade record.
// Returns ErrConflict if there is already an active upgrade for this client.
func (s *Store) CreateUpgrade(ctx context.Context, up *Upgrade) error {
	if up.ID == "" {
		up.ID = NewUpgradeID()
	}
	if up.CreatedAt.IsZero() {
		up.CreatedAt = time.Now().Truncate(time.Second)
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO upgrades (id, client_id, package_id, from_version, to_version, status, stage, error, operator, created_at, sent_at, forced)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		up.ID, up.ClientID, up.PackageID, up.FromVersion, up.ToVersion, up.Status, up.Stage, up.Error, up.Operator, up.CreatedAt.Unix(), nt(up.SentAt), b2i(up.Forced))
	if err != nil {
		return mapErr(err)
	}
	return nil
}

// UpgradeByID returns the upgrade with the given ID.
func (s *Store) UpgradeByID(ctx context.Context, id string) (*Upgrade, error) {
	return scanUpgrade(s.DB.QueryRowContext(ctx, `SELECT `+upgradeCols+` FROM upgrades WHERE id=?`, id))
}

// ActiveUpgrade returns the currently active upgrade for a client (if any).
func (s *Store) ActiveUpgrade(ctx context.Context, clientID string) (*Upgrade, error) {
	return scanUpgrade(s.DB.QueryRowContext(ctx, `SELECT `+upgradeCols+`
		FROM upgrades WHERE client_id=? AND status IN (`+upgradeActiveList+`)`, clientID))
}

// ListUpgrades returns upgrades matching the filter.
// If ClientID is non-empty, filters by client.
// If Status is non-empty, filters by status.
func (s *Store) ListUpgrades(ctx context.Context, filter UpgradeFilter) ([]Upgrade, error) {
	var args []any
	var conditions []string

	if filter.ClientID != "" {
		conditions = append(conditions, "client_id=?")
		args = append(args, filter.ClientID)
	}
	if filter.Status != "" {
		conditions = append(conditions, "status=?")
		args = append(args, filter.Status)
	}

	query := `SELECT ` + upgradeCols + ` FROM upgrades`
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC"

	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanUpgrades(rows)
}

// FinishUpgrade moves an in-progress or unknown upgrade to a terminal status.
// A late event can close a task the sweeper already marked unknown.
// Canceled, failed, and succeeded rows are left as they are.
// Returns ErrNotFound if no row was updated.
func (s *Store) FinishUpgrade(ctx context.Context, id, status, stage, errMsg string, now time.Time) error {
	switch status {
	case UpgradeSucceeded, UpgradeFailed, UpgradeUnknown:
	default:
		return fmt.Errorf("finish upgrade %s: invalid terminal status %q", id, status)
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET status=?, stage=?, error=?, finished_at=?
		WHERE id=? AND status IN (`+upgradeFinishList+`)`, status, stage, errMsg, now.Unix(), id)
	return affected(res, err)
}

// MarkUpgradeSent moves a queued upgrade to sent and records sent_at.
func (s *Store) MarkUpgradeSent(ctx context.Context, id string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET status=?, sent_at=?
		WHERE id=? AND status='queued'`, UpgradeSent, now.Unix(), id)
	return affected(res, err)
}

// MarkUpgradeAccepted records that the client accepted the command.
// sent_at is refreshed so the stale window starts at acceptance.
func (s *Store) MarkUpgradeAccepted(ctx context.Context, id string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET status=?, stage=?, sent_at=?
		WHERE id=? AND status IN (`+upgradeAckList+`)`, UpgradeAccepted, "accepted", now.Unix(), id)
	return affected(res, err)
}

// UpdateUpgradeStage records the stage reported by the client for an
// in-progress upgrade without finishing it.
func (s *Store) UpdateUpgradeStage(ctx context.Context, id, stage string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET stage=?
		WHERE id=? AND status IN (`+upgradeStageList+`)`, stage, id)
	return affected(res, err)
}

// TouchUpgrade slides the activity clock used by the stale sweeper.
func (s *Store) TouchUpgrade(ctx context.Context, id string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET sent_at=?
		WHERE id=? AND status IN (`+upgradeStageList+`)`, now.Unix(), id)
	return affected(res, err)
}

// MarkUpgradeRestarting marks an upgrade as restarting after shutdown.
// sent_at is kept if already set.
func (s *Store) MarkUpgradeRestarting(ctx context.Context, id, stage string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET status=?, stage=?, sent_at=COALESCE(sent_at, ?)
		WHERE id=? AND status IN ('queued', 'sent', 'accepted')`, UpgradeRestarting, stage, now.Unix(), id)
	return affected(res, err)
}

// FailUpgradeIfSent marks a still-unacknowledged upgrade as failed.
// A later accept or progress leaves the row alone.
func (s *Store) FailUpgradeIfSent(ctx context.Context, id, stage, errMsg string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET status=?, stage=?, error=?, finished_at=?
		WHERE id=? AND status=?`, UpgradeFailed, stage, errMsg, now.Unix(), id, UpgradeSent)
	return affected(res, err)
}

// ExpireStaleUpgrades marks sent, accepted, or restarting upgrades whose
// sent_at is before the cutoff as unknown and returns them.
func (s *Store) ExpireStaleUpgrades(ctx context.Context, before, now time.Time) ([]Upgrade, error) {
	rows, err := s.DB.QueryContext(ctx, `UPDATE upgrades SET status=?, error='no result from client', finished_at=?
		WHERE status IN (`+upgradeStageList+`) AND sent_at < ?
		RETURNING `+upgradeCols,
		UpgradeUnknown, now.Unix(), before.Unix())
	if err != nil {
		return nil, fmt.Errorf("expire stale upgrades: %w", err)
	}
	return scanUpgrades(rows)
}

// CancelUpgrade cancels a queued upgrade.
func (s *Store) CancelUpgrade(ctx context.Context, id string, now time.Time) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE upgrades SET status=?, finished_at=?
		WHERE id=? AND status='queued'`, UpgradeCanceled, now.Unix(), id)
	return affected(res, err)
}

// PackageSHAInUse reports whether any package still references the file
// with the given sha256.
func (s *Store) PackageSHAInUse(ctx context.Context, sha string) (bool, error) {
	var used bool
	if err := s.DB.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM upgrade_packages WHERE sha256=?)`, sha).Scan(&used); err != nil {
		return false, fmt.Errorf("check sha256 references: %w", err)
	}
	return used, nil
}

// CreateDownloadToken creates a token for downloading an upgrade package.
// The raw token is 32 random bytes, base64url-encoded (protocol.md 8.6).
// Only its hash is stored.
func (s *Store) CreateDownloadToken(ctx context.Context, upgradeID, clientID string, expiresAt time.Time) (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("download token: %w", err)
	}
	raw := base64.RawURLEncoding.EncodeToString(buf[:])
	hash := token.Hash(raw)

	_, err := s.DB.ExecContext(ctx, `INSERT INTO download_tokens (hash, upgrade_id, client_id, expires_at, downloads)
		VALUES (?, ?, ?, ?, 0)`, hash, upgradeID, clientID, expiresAt.Unix())
	if err != nil {
		return "", err
	}
	return raw, nil
}

// PeekDownloadToken reports the upgrade id for a live token without consuming a download.
func (s *Store) PeekDownloadToken(ctx context.Context, hash string, now time.Time) (string, error) {
	var upgradeID string
	err := s.DB.QueryRowContext(ctx, `SELECT upgrade_id FROM download_tokens
		WHERE hash=? AND expires_at>? AND downloads < ?`, hash, now.Unix(), maxUpgradeDownloads).Scan(&upgradeID)
	if err != nil {
		return "", mapErr(err)
	}
	return upgradeID, nil
}

// ConsumeDownloadToken consumes one download from a token and returns the upgrade ID.
// Returns ("", ErrNotFound) if token is expired, exhausted, or invalid.
// Concurrent calls are safe: the UPDATE is atomic.
func (s *Store) ConsumeDownloadToken(ctx context.Context, hash string, now time.Time) (string, error) {
	var upgradeID, clientID string
	var expiresAt int64

	err := s.DB.QueryRowContext(ctx, `UPDATE download_tokens
		SET downloads = downloads + 1
		WHERE hash=? AND expires_at>? AND downloads < ?
		RETURNING upgrade_id, client_id, expires_at`, hash, now.Unix(), maxUpgradeDownloads).Scan(&upgradeID, &clientID, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	return upgradeID, nil
}

// scanUpgradePackage scans a single row into an UpgradePackage.
func scanUpgradePackage(r scanner) (*UpgradePackage, error) {
	var p UpgradePackage
	var created int64
	if err := r.Scan(&p.ID, &p.Version, &p.Arch, &p.SHA256, &p.Size, &p.Filename, &p.UploadedBy, &created); err != nil {
		return nil, mapErr(err)
	}
	p.CreatedAt = ut(created)
	return &p, nil
}

// scanUpgradePackages scans multiple rows into UpgradePackage slices.
func scanUpgradePackages(rows *sql.Rows) ([]UpgradePackage, error) {
	defer rows.Close()
	var out []UpgradePackage
	for rows.Next() {
		p, err := scanUpgradePackage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// scanUpgrade scans a single row into an Upgrade.
func scanUpgrade(r scanner) (*Upgrade, error) {
	var u Upgrade
	var created, sent, finished sql.NullInt64
	var forced int
	if err := r.Scan(&u.ID, &u.ClientID, &u.PackageID, &u.FromVersion, &u.ToVersion,
		&u.Status, &u.Stage, &u.Error, &u.Operator, &created, &sent, &finished, &forced); err != nil {
		return nil, mapErr(err)
	}
	u.CreatedAt, u.SentAt, u.FinishedAt = tn(created), tn(sent), tn(finished)
	u.Forced = forced != 0
	return &u, nil
}

// scanUpgrades scans multiple rows into Upgrade slices.
func scanUpgrades(rows *sql.Rows) ([]Upgrade, error) {
	defer rows.Close()
	var out []Upgrade
	for rows.Next() {
		u, err := scanUpgrade(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// UpgradeFilter filters upgrades by client and/or status.
type UpgradeFilter struct {
	ClientID string
	Status   string
}

// NewUpgradeID returns a random upgrade identifier like "upg_xxx".
func NewUpgradeID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return "upg_" + string(b)
}
