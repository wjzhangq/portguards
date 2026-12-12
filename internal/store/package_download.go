package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/wjzhangq/portguards/internal/token"
)

// newDownloadToken returns a raw 32-byte base64url token and its stored hash.
func newDownloadToken() (string, string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", "", fmt.Errorf("download token: %w", err)
	}
	raw := base64.RawURLEncoding.EncodeToString(buf[:])
	return raw, token.Hash(raw), nil
}

// CreatePackageDownloadToken creates a token for a manual package download.
// The raw token is returned once. Only its hash is stored.
func (s *Store) CreatePackageDownloadToken(ctx context.Context, packageID int64, expiresAt time.Time) (string, error) {
	raw, hash, err := newDownloadToken()
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO package_download_tokens (hash, package_id, expires_at, downloads)
		VALUES (?, ?, ?, 0)`, hash, packageID, expiresAt.Unix())
	if err != nil {
		return "", err
	}
	return raw, nil
}

// PeekPackageDownloadToken reports the package id for a live token without consuming a download.
func (s *Store) PeekPackageDownloadToken(ctx context.Context, hash string, now time.Time) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT package_id FROM package_download_tokens
		WHERE hash=? AND expires_at>? AND downloads < ?`, hash, now.Unix(), maxUpgradeDownloads).Scan(&id)
	if err != nil {
		return 0, mapErr(err)
	}
	return id, nil
}

// ConsumePackageDownloadToken consumes one download and returns the package id.
func (s *Store) ConsumePackageDownloadToken(ctx context.Context, hash string, now time.Time) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `UPDATE package_download_tokens
		SET downloads = downloads + 1
		WHERE hash=? AND expires_at>? AND downloads < ?
		RETURNING package_id`, hash, now.Unix(), maxUpgradeDownloads).Scan(&id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return id, nil
}
