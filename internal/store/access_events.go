package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// AccessEvent is one sampled (port, kind, ip, mac) aggregate (protocol.md 7.6).
// Samples is a rate-limited count, not an estimated total.
type AccessEvent struct {
	ID         int64     `json:"id"`
	ClientID   string    `json:"-"`
	Port       int       `json:"port"`
	Kind       string    `json:"kind"`
	IP         string    `json:"ip"`
	MAC        string    `json:"mac,omitempty"`
	Samples    int64     `json:"samples"`
	SampleRate int64     `json:"sample_rate"`
	FirstSeen  time.Time `json:"first_seen"`
	LastSeen   time.Time `json:"last_seen"`
	ReceivedAt time.Time `json:"received_at"`
}

// AccessFilter selects access events of one client. Times apply to last_seen.
type AccessFilter struct {
	Kind     string
	IP       string
	Port     int
	From, To time.Time
	Limit    int
	Offset   int
}

// AddAccessEvents stores one access_events message. dropped is the overflow
// count of this report; a zero count received within burst of the previous
// update is a later chunk and leaves the stored count unchanged.
func (s *Store) AddAccessEvents(ctx context.Context, clientID string, evs []AccessEvent, dropped int64, now time.Time, burst time.Duration) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	if err := insertAccessEvents(ctx, tx, clientID, evs); err != nil {
		return err
	}
	if err := noteOverflow(ctx, tx, clientID, dropped, now, burst); err != nil {
		return err
	}
	return tx.Commit()
}

func requireClient(ctx context.Context, tx *sql.Tx, id string) error {
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM clients WHERE id=?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func insertAccessEvents(ctx context.Context, tx *sql.Tx, clientID string, evs []AccessEvent) error {
	const q = `INSERT INTO access_events (client_id, port, kind, ip, mac, samples, sample_rate,
		first_seen, last_seen, received_at) VALUES (?,?,?,?,?,?,?,?,?,?)`
	for _, e := range evs {
		if _, err := tx.ExecContext(ctx, q, clientID, e.Port, e.Kind, e.IP, e.MAC, e.Samples, e.SampleRate,
			e.FirstSeen.Unix(), e.LastSeen.Unix(), e.ReceivedAt.Unix()); err != nil {
			return err
		}
	}
	return nil
}

// noteOverflow records the latest report's overflow count. A zero count
// inside burst is a continuation chunk (only the first chunk carries the
// real total) and is ignored.
func noteOverflow(ctx context.Context, tx *sql.Tx, clientID string, dropped int64, now time.Time, burst time.Duration) error {
	if dropped == 0 && burst > 0 {
		var prevAt int64
		err := tx.QueryRowContext(ctx, `SELECT at FROM access_overflow WHERE client_id=?`, clientID).Scan(&prevAt)
		if err == nil && now.Sub(time.Unix(prevAt, 0)) < burst {
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO access_overflow (client_id, dropped, at) VALUES (?,?,?)
		ON CONFLICT(client_id) DO UPDATE SET dropped=excluded.dropped, at=excluded.at`,
		clientID, dropped, now.Unix())
	return err
}

// AccessOverflow returns the latest report's overflow count. A missing row
// is a zero count at the zero time.
func (s *Store) AccessOverflow(ctx context.Context, clientID string) (int64, time.Time, error) {
	var dropped, at int64
	err := s.DB.QueryRowContext(ctx, `SELECT dropped, at FROM access_overflow WHERE client_id=?`, clientID).Scan(&dropped, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, nil
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	return dropped, ut(at), nil
}

func accessWhere(clientID string, f AccessFilter) (string, []any) {
	conds := []string{"client_id=?"}
	args := []any{clientID}
	add := func(c string, v any) { conds = append(conds, c); args = append(args, v) }
	if f.Kind != "" {
		add("kind=?", f.Kind)
	}
	if f.IP != "" {
		add("ip=?", f.IP)
	}
	if f.Port != 0 {
		add("port=?", f.Port)
	}
	if !f.From.IsZero() {
		add("last_seen>=?", f.From.Unix())
	}
	if !f.To.IsZero() {
		add("last_seen<=?", f.To.Unix())
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// QueryAccessEvents returns matching events newest first plus the total count.
func (s *Store) QueryAccessEvents(ctx context.Context, clientID string, f AccessFilter) ([]AccessEvent, int, error) {
	where, args := accessWhere(clientID, f)
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM access_events`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, client_id, port, kind, ip, mac, samples, sample_rate,
		first_seen, last_seen, received_at FROM access_events`+where+
		` ORDER BY last_seen DESC, samples DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, max(f.Offset, 0))...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, err := scanAccessEvents(rows)
	return out, total, err
}

func scanAccessEvents(rows *sql.Rows) ([]AccessEvent, error) {
	out := []AccessEvent{}
	for rows.Next() {
		var e AccessEvent
		var first, last, recv int64
		if err := rows.Scan(&e.ID, &e.ClientID, &e.Port, &e.Kind, &e.IP, &e.MAC, &e.Samples, &e.SampleRate,
			&first, &last, &recv); err != nil {
			return nil, err
		}
		e.FirstSeen, e.LastSeen, e.ReceivedAt = ut(first), ut(last), ut(recv)
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeAccessEvents deletes events and overflow marks older than t.
// It returns the number of event rows removed.
func (s *Store) PurgeAccessEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM access_events WHERE received_at<?`, before.Unix())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM access_overflow WHERE at<?`, before.Unix()); err != nil {
		return 0, err
	}
	return n, nil
}
