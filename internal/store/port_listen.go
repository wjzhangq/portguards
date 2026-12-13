package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// PortListen is the server's memory of one port's listen streak.
// Zero times mean the client has not reported that moment.
type PortListen struct {
	Port        int
	Listening   bool
	ListenSince time.Time
	ClosedAt    time.Time
	LastAccess  time.Time
	Dismissed   bool
}

type reportedPort struct {
	Port        int        `json:"port"`
	Open        *bool      `json:"open"`
	ListenSince *time.Time `json:"listen_since"`
	ClosedAt    *time.Time `json:"closed_at"`
	LastAccess  *time.Time `json:"last_access"`
}

// ApplyPortReport folds one ports_report into port_listen.
// Client-supplied times win. When a time is omitted, a later report can
// fill it from a transition; the first report for a client does not.
func (s *Store) ApplyPortReport(ctx context.Context, clientID string, raw json.RawMessage, at time.Time) error {
	rows, ok := parseReportPorts(raw)
	if !ok {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	prev, base, err := loadListen(ctx, tx, clientID)
	if err != nil {
		return err
	}
	next := mergeListen(prev, base, rows, at.UTC().Truncate(time.Second))
	if err := saveListen(ctx, tx, clientID, next); err != nil {
		return err
	}
	if !base {
		if err := markBaseline(ctx, tx, clientID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func parseReportPorts(raw json.RawMessage) ([]reportedPort, bool) {
	var body struct {
		Ports []json.RawMessage `json:"ports"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &body) != nil || body.Ports == nil {
		return nil, false
	}
	out := make([]reportedPort, 0, len(body.Ports))
	for _, rawRow := range body.Ports {
		var row reportedPort
		if json.Unmarshal(rawRow, &row) != nil || row.Port < 1 || row.Port > 65535 {
			continue
		}
		out = append(out, row)
	}
	return out, true
}

func loadListen(ctx context.Context, tx *sql.Tx, clientID string) ([]PortListen, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT port, listening, listen_since, closed_at, last_access, dismissed
		FROM port_listen WHERE client_id=?`, clientID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []PortListen
	for rows.Next() {
		p, err := scanListen(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	var n int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM port_listen_baseline WHERE client_id=?`, clientID).Scan(&n)
	return out, n > 0, err
}

func scanListen(sc scanner) (PortListen, error) {
	var p PortListen
	var listening, dismissed int
	var since, closed, access sql.NullInt64
	err := sc.Scan(&p.Port, &listening, &since, &closed, &access, &dismissed)
	if err != nil {
		return p, err
	}
	p.Listening, p.Dismissed = listening != 0, dismissed != 0
	p.ListenSince, p.ClosedAt, p.LastAccess = tn(since), tn(closed), tn(access)
	return p, nil
}

func saveListen(ctx context.Context, tx *sql.Tx, clientID string, rows []PortListen) error {
	const q = `INSERT INTO port_listen (client_id, port, listening, listen_since, closed_at, last_access, dismissed)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(client_id, port) DO UPDATE SET listening=excluded.listening,
			listen_since=excluded.listen_since, closed_at=excluded.closed_at,
			last_access=excluded.last_access, dismissed=excluded.dismissed`
	for _, p := range rows {
		_, err := tx.ExecContext(ctx, q, clientID, p.Port, b2i(p.Listening), nt(p.ListenSince), nt(p.ClosedAt),
			nt(p.LastAccess), b2i(p.Dismissed))
		if err != nil {
			return err
		}
	}
	return nil
}

func markBaseline(ctx context.Context, tx *sql.Tx, clientID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO port_listen_baseline (client_id) VALUES (?)
		ON CONFLICT(client_id) DO NOTHING`, clientID)
	return err
}

func mergeListen(prev []PortListen, baselined bool, rows []reportedPort, at time.Time) []PortListen {
	by := map[int]PortListen{}
	for _, p := range prev {
		by[p.Port] = p
	}
	seen := map[int]bool{}
	for _, row := range rows {
		seen[row.Port] = true
		cur, existed := by[row.Port]
		by[row.Port] = applyListenRow(cur, existed, row, baselined, at)
	}
	if baselined {
		closeMissing(by, seen, at)
	}
	out := make([]PortListen, 0, len(by))
	for _, p := range by {
		out = append(out, p)
	}
	return out
}

func applyListenRow(cur PortListen, existed bool, row reportedPort, baselined bool, at time.Time) PortListen {
	cur.Port = row.Port
	if row.LastAccess != nil {
		cur.LastAccess = row.LastAccess.UTC()
	}
	if row.ListenSince != nil {
		cur.ListenSince = row.ListenSince.UTC()
	}
	if row.Open == nil {
		if row.ClosedAt != nil {
			cur.ClosedAt = row.ClosedAt.UTC()
		}
		return cur
	}
	return applyOpen(cur, existed, row, baselined, at, *row.Open)
}

func applyOpen(cur PortListen, existed bool, row reportedPort, baselined bool, at time.Time, open bool) PortListen {
	if open {
		if row.ListenSince == nil && baselined && (!existed || !cur.Listening) {
			cur.ListenSince = at
		}
		cur.Listening, cur.Dismissed, cur.ClosedAt = true, false, time.Time{}
		return cur
	}
	wasListening := existed && cur.Listening
	cur.Listening = false
	switch {
	case row.ClosedAt != nil:
		cur.ClosedAt = row.ClosedAt.UTC()
	case baselined && wasListening:
		cur.ClosedAt = at
	}
	return cur
}

func closeMissing(by map[int]PortListen, seen map[int]bool, at time.Time) {
	for port, cur := range by {
		if seen[port] || !cur.Listening {
			continue
		}
		cur.Listening, cur.ClosedAt = false, at
		by[port] = cur
	}
}

// PortListens returns every stored listen row for a client.
func (s *Store) PortListens(ctx context.Context, clientID string) ([]PortListen, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT port, listening, listen_since, closed_at, last_access, dismissed
		FROM port_listen WHERE client_id=?`, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PortListen
	for rows.Next() {
		p, err := scanListen(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PortListen returns one row. ErrNotFound when the port was never reported.
func (s *Store) PortListen(ctx context.Context, clientID string, port int) (PortListen, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT port, listening, listen_since, closed_at, last_access, dismissed
		FROM port_listen WHERE client_id=? AND port=?`, clientID, port)
	p, err := scanListen(row)
	if err != nil {
		return PortListen{}, mapErr(err)
	}
	return p, nil
}

// DismissPortListen hides a closed port until it is observed listening again.
func (s *Store) DismissPortListen(ctx context.Context, clientID string, port int) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO port_listen (client_id, port, listening, dismissed)
		VALUES (?,?,0,1)
		ON CONFLICT(client_id, port) DO UPDATE SET dismissed=1, listening=0`, clientID, port)
	return err
}

// LatestAccessByPort is the newest sampled access_events.last_seen per port.
// Rejected attempts count: a port that only sees drops is still in use.
func (s *Store) LatestAccessByPort(ctx context.Context, clientID string) (map[int]time.Time, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT port, MAX(last_seen) FROM access_events
		WHERE client_id=? GROUP BY port`, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]time.Time{}
	for rows.Next() {
		var port int
		var seen int64
		if err := rows.Scan(&port, &seen); err != nil {
			return nil, err
		}
		out[port] = ut(seen)
	}
	return out, rows.Err()
}
