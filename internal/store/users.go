package store

import (
	"context"
	"database/sql"
	"time"
)

type User struct {
	Itcode      string    `json:"itcode"`
	IsAdmin     bool      `json:"is_admin"`
	CreatedAt   time.Time `json:"created_at"`
	LastLoginAt time.Time `json:"last_login_at"`
	LastLoginIP string    `json:"last_login_ip"`
}

const userCols = `itcode, is_admin, created_at, last_login_at, last_login_ip`

func scanUser(r scanner) (*User, error) {
	var u User
	var created int64
	var last sql.NullInt64
	if err := r.Scan(&u.Itcode, &u.IsAdmin, &created, &last, &u.LastLoginIP); err != nil {
		return nil, mapErr(err)
	}
	u.CreatedAt, u.LastLoginAt = ut(created), tn(last)
	return &u, nil
}

func (s *Store) GetUser(ctx context.Context, itcode string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE itcode=?`, itcode))
}

func (s *Store) CreateUser(ctx context.Context, itcode string, admin bool) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO users (itcode, is_admin, created_at) VALUES (?, ?, ?)`,
		itcode, b2i(admin), time.Now().Unix())
	return mapErr(err)
}

// EnsureUser creates a normal user if it does not exist yet.
func (s *Store) EnsureUser(ctx context.Context, itcode string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO users (itcode, is_admin, created_at) VALUES (?, 0, ?)
		ON CONFLICT(itcode) DO NOTHING`, itcode, time.Now().Unix())
	return err
}

// EnsureAdmin creates the user as admin or promotes an existing user.
func (s *Store) EnsureAdmin(ctx context.Context, itcode string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO users (itcode, is_admin, created_at) VALUES (?, 1, ?)
		ON CONFLICT(itcode) DO UPDATE SET is_admin=1`, itcode, time.Now().Unix())
	return err
}

func (s *Store) SetAdmin(ctx context.Context, itcode string, admin bool) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE users SET is_admin=? WHERE itcode=?`, b2i(admin), itcode))
}

func (s *Store) TouchLogin(ctx context.Context, itcode string, at time.Time, ip string) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE users SET last_login_at=?, last_login_ip=? WHERE itcode=?`,
		at.Unix(), ip, itcode))
}

func (s *Store) DeleteUser(ctx context.Context, itcode string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM users WHERE itcode=?`, itcode))
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY itcode`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}
