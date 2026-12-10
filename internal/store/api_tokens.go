package store

import (
	"context"
	"database/sql"
	"time"
)

// API token statuses.
const (
	TokenEnabled  = "enabled"
	TokenDisabled = "disabled"
	TokenRevoked  = "revoked"
)

type APIToken struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Hash       string    `json:"-"`
	Itcode     string    `json:"itcode"`
	Status     string    `json:"status"`
	ExpiresAt  time.Time `json:"expires_at"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
}

const atCols = `id, name, token_hash, itcode, status, expires_at, created_at, last_used_at`

func scanAPIToken(r scanner) (*APIToken, error) {
	var t APIToken
	var created int64
	var exp, used sql.NullInt64
	if err := r.Scan(&t.ID, &t.Name, &t.Hash, &t.Itcode, &t.Status, &exp, &created, &used); err != nil {
		return nil, mapErr(err)
	}
	t.ExpiresAt, t.CreatedAt, t.LastUsedAt = tn(exp), ut(created), tn(used)
	return &t, nil
}

// CreateAPIToken stores a new token; a zero expiresAt means it never expires.
func (s *Store) CreateAPIToken(ctx context.Context, name, hash, itcode string, expiresAt time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO api_tokens (name, token_hash, itcode, status, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, name, hash, itcode, TokenEnabled, nt(expiresAt), time.Now().Unix())
	if err != nil {
		return 0, mapErr(err)
	}
	return res.LastInsertId()
}

func (s *Store) APITokenByHash(ctx context.Context, hash string) (*APIToken, error) {
	return scanAPIToken(s.DB.QueryRowContext(ctx, `SELECT `+atCols+` FROM api_tokens WHERE token_hash=?`, hash))
}

func (s *Store) APITokenByID(ctx context.Context, id int64) (*APIToken, error) {
	return scanAPIToken(s.DB.QueryRowContext(ctx, `SELECT `+atCols+` FROM api_tokens WHERE id=?`, id))
}

func (s *Store) SetAPITokenStatus(ctx context.Context, id int64, status string) error {
	return setTokenStatus(ctx, s.DB, "api_tokens", id, status)
}

func (s *Store) TouchAPIToken(ctx context.Context, id int64, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE api_tokens SET last_used_at=? WHERE id=?`, at.Unix(), id)
	return err
}

func (s *Store) ListAPITokens(ctx context.Context) ([]APIToken, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+atCols+` FROM api_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// setTokenStatus changes status; a revoked token can never change again.
func setTokenStatus(ctx context.Context, db *sql.DB, table string, id int64, status string) error {
	var cur string
	if err := db.QueryRowContext(ctx, `SELECT status FROM `+table+` WHERE id=?`, id).Scan(&cur); err != nil {
		return mapErr(err)
	}
	if cur == TokenRevoked {
		return ErrConflict
	}
	return affected(db.ExecContext(ctx, `UPDATE `+table+` SET status=? WHERE id=?`, status, id))
}
