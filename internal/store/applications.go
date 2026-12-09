package store

import (
	"context"
	"database/sql"
	"time"
)

// Application is a self-service access grant.
type Application struct {
	ID          int64     `json:"id"`
	Itcode      string    `json:"itcode"`
	ClientID    string    `json:"client_id"`
	Port        int       `json:"port"`
	TargetType  string    `json:"target_type"`
	TargetValue string    `json:"target_value"`
	CreatedAt   time.Time `json:"created_at"`
	LastHitAt   time.Time `json:"last_hit_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

const appCols = `id, itcode, client_id, port, target_type, target_value, created_at, last_hit_at, expires_at`

func scanApp(r scanner) (*Application, error) {
	var a Application
	var created, exp int64
	var hit sql.NullInt64
	if err := r.Scan(&a.ID, &a.Itcode, &a.ClientID, &a.Port, &a.TargetType, &a.TargetValue, &created, &hit, &exp); err != nil {
		return nil, mapErr(err)
	}
	a.CreatedAt, a.LastHitAt, a.ExpiresAt = ut(created), tn(hit), ut(exp)
	return &a, nil
}

func (s *Store) queryApps(ctx context.Context, where string, args ...any) ([]Application, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+appCols+` FROM applications `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Application
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *Store) CreateApplication(ctx context.Context, a *Application) error {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO applications (itcode, client_id, port, target_type, target_value,
		created_at, last_hit_at, expires_at) VALUES (?,?,?,?,?,?,?,?)`, a.Itcode, a.ClientID, a.Port, a.TargetType,
		a.TargetValue, a.CreatedAt.Unix(), nt(a.LastHitAt), a.ExpiresAt.Unix())
	if err != nil {
		return mapErr(err)
	}
	a.ID, err = res.LastInsertId()
	return err
}

func (s *Store) ApplicationByID(ctx context.Context, id int64) (*Application, error) {
	return scanApp(s.DB.QueryRowContext(ctx, `SELECT `+appCols+` FROM applications WHERE id=?`, id))
}

func (s *Store) ApplicationByTarget(ctx context.Context, clientID string, port int, typ, value string) (*Application, error) {
	return scanApp(s.DB.QueryRowContext(ctx, `SELECT `+appCols+` FROM applications
		WHERE client_id=? AND port=? AND target_type=? AND target_value=?`, clientID, port, typ, value))
}

func (s *Store) ApplicationsByUser(ctx context.Context, itcode string) ([]Application, error) {
	return s.queryApps(ctx, `WHERE itcode=? ORDER BY id DESC`, itcode)
}

func (s *Store) ApplicationsByClient(ctx context.Context, clientID string) ([]Application, error) {
	return s.queryApps(ctx, `WHERE client_id=? ORDER BY id`, clientID)
}

func (s *Store) ExpiredApplications(ctx context.Context, now time.Time) ([]Application, error) {
	return s.queryApps(ctx, `WHERE expires_at<=? ORDER BY id`, now.Unix())
}

func (s *Store) UpdateApplicationHit(ctx context.Context, id int64, hit, expires time.Time) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE applications SET last_hit_at=?, expires_at=? WHERE id=?`,
		hit.Unix(), expires.Unix(), id))
}

func (s *Store) DeleteApplication(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM applications WHERE id=?`, id))
}

func (s *Store) CountApplicationsByUser(ctx context.Context) (map[string]int, error) {
	return countBy[string](ctx, s, `SELECT itcode, COUNT(*) FROM applications GROUP BY itcode`)
}

func countBy[K comparable](ctx context.Context, s *Store, q string) (map[K]int, error) {
	rows, err := s.DB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[K]int{}
	for rows.Next() {
		var k K
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}
