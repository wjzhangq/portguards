package store

import (
	"context"
	"database/sql"
	"time"
)

const (
	TokenEnabled  = "enabled"
	TokenDisabled = "disabled"
	TokenRevoked  = "revoked"
)

type ClientToken struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Hash       string    `json:"-"`
	Status     string    `json:"status"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
	Plain      string    `json:"-"`        // clear text; empty for tokens created before it was stored
	Viewable   bool      `json:"viewable"` // Plain != ""
}

const ctCols = `id, name, token_hash, status, created_by, created_at, last_used_at, token_plain`

func scanClientToken(r scanner) (*ClientToken, error) {
	var t ClientToken
	var created int64
	var used sql.NullInt64
	if err := r.Scan(&t.ID, &t.Name, &t.Hash, &t.Status, &t.CreatedBy, &created, &used, &t.Plain); err != nil {
		return nil, mapErr(err)
	}
	t.CreatedAt, t.LastUsedAt = ut(created), tn(used)
	t.Viewable = t.Plain != ""
	return &t, nil
}

func (s *Store) CreateClientToken(ctx context.Context, name, hash, plain, by string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO client_tokens
		(name, token_hash, token_plain, status, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, name, hash, plain, TokenEnabled, by, time.Now().Unix())
	if err != nil {
		return 0, mapErr(err)
	}
	return res.LastInsertId()
}

func (s *Store) ClientTokenByHash(ctx context.Context, hash string) (*ClientToken, error) {
	return scanClientToken(s.DB.QueryRowContext(ctx, `SELECT `+ctCols+` FROM client_tokens WHERE token_hash=?`, hash))
}

func (s *Store) ClientTokenByID(ctx context.Context, id int64) (*ClientToken, error) {
	return scanClientToken(s.DB.QueryRowContext(ctx, `SELECT `+ctCols+` FROM client_tokens WHERE id=?`, id))
}

// SetClientTokenStatus changes status; a revoked token can never change again.
func (s *Store) SetClientTokenStatus(ctx context.Context, id int64, status string) error {
	return setTokenStatus(ctx, s.DB, "client_tokens", id, status)
}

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

func (s *Store) TouchClientToken(ctx context.Context, id int64, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE client_tokens SET last_used_at=? WHERE id=?`, at.Unix(), id)
	return err
}

func (s *Store) ListClientTokens(ctx context.Context) ([]ClientToken, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+ctCols+` FROM client_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClientToken
	for rows.Next() {
		t, err := scanClientToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}
