package store

import (
	"context"
	"time"
)

// Address is one entry in a user's address book.
type Address struct {
	ID          int64     `json:"id"`
	Itcode      string    `json:"itcode"`
	TargetType  string    `json:"target_type"`
	TargetValue string    `json:"target_value"`
	Label       string    `json:"label"`
	CreatedAt   time.Time `json:"created_at"`
}

const addrCols = `id, itcode, target_type, target_value, label, created_at`

func scanAddress(r scanner) (*Address, error) {
	var a Address
	var created int64
	if err := r.Scan(&a.ID, &a.Itcode, &a.TargetType, &a.TargetValue, &a.Label, &created); err != nil {
		return nil, mapErr(err)
	}
	a.CreatedAt = ut(created)
	return &a, nil
}

// CreateAddress inserts a and sets its ID and CreatedAt.
// A duplicate (itcode, type, value) returns ErrConflict.
func (s *Store) CreateAddress(ctx context.Context, a *Address) error {
	now := time.Now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO address_book (itcode, target_type, target_value, label, created_at)
		VALUES (?, ?, ?, ?, ?)`, a.Itcode, a.TargetType, a.TargetValue, a.Label, now.Unix())
	if err != nil {
		return mapErr(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	a.ID, a.CreatedAt = id, ut(now.Unix())
	return nil
}

// AddressesByUser lists the user's addresses, oldest first.
func (s *Store) AddressesByUser(ctx context.Context, itcode string) ([]Address, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+addrCols+` FROM address_book WHERE itcode=? ORDER BY id`, itcode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Address
	for rows.Next() {
		a, err := scanAddress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// AddressByID returns the address only if it belongs to itcode.
func (s *Store) AddressByID(ctx context.Context, itcode string, id int64) (*Address, error) {
	return scanAddress(s.DB.QueryRowContext(ctx,
		`SELECT `+addrCols+` FROM address_book WHERE id=? AND itcode=?`, id, itcode))
}

func (s *Store) UpdateAddressLabel(ctx context.Context, itcode string, id int64, label string) error {
	return affected(s.DB.ExecContext(ctx,
		`UPDATE address_book SET label=? WHERE id=? AND itcode=?`, label, id, itcode))
}

func (s *Store) DeleteAddress(ctx context.Context, itcode string, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM address_book WHERE id=? AND itcode=?`, id, itcode))
}

// DeleteAddressesByUser removes every address of itcode (used on user deletion).
func (s *Store) DeleteAddressesByUser(ctx context.Context, itcode string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM address_book WHERE itcode=?`, itcode)
	return err
}
