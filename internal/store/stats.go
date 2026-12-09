package store

import (
	"context"
	"time"
)

// StatRow is one raw cumulative counter sample for a port.
type StatRow struct {
	ClientID    string    `json:"-"`
	Port        int       `json:"port"`
	TS          time.Time `json:"ts"`
	BootID      string    `json:"boot_id"`
	Allowed     int64     `json:"allowed"`
	Dropped     int64     `json:"dropped"`
	Blacklisted int64     `json:"blacklisted"`
}

func (s *Store) InsertStats(ctx context.Context, rows []StatRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := tx.PrepareContext(ctx, `INSERT INTO stats (client_id, port, ts, boot_id, allowed, dropped, blacklisted)
		VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range rows {
		if _, err := st.ExecContext(ctx, r.ClientID, r.Port, r.TS.Unix(), r.BootID, r.Allowed, r.Dropped, r.Blacklisted); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// QueryStats returns rows ordered by port then time. port 0 means all ports;
// zero from/to means unbounded.
func (s *Store) QueryStats(ctx context.Context, clientID string, port int, from, to time.Time) ([]StatRow, error) {
	q := `SELECT port, ts, boot_id, allowed, dropped, blacklisted FROM stats WHERE client_id=?`
	args := []any{clientID}
	if port != 0 {
		q += ` AND port=?`
		args = append(args, port)
	}
	if !from.IsZero() {
		q += ` AND ts>=?`
		args = append(args, from.Unix())
	}
	if !to.IsZero() {
		q += ` AND ts<=?`
		args = append(args, to.Unix())
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY port, ts`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StatRow
	for rows.Next() {
		r := StatRow{ClientID: clientID}
		var ts int64
		if err := rows.Scan(&r.Port, &ts, &r.BootID, &r.Allowed, &r.Dropped, &r.Blacklisted); err != nil {
			return nil, err
		}
		r.TS = ut(ts)
		out = append(out, r)
	}
	return out, rows.Err()
}

// PurgeStats deletes rows older than before and returns how many were removed.
func (s *Store) PurgeStats(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM stats WHERE ts<?`, before.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
