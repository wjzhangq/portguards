package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// EgressEvent is one outbound anomaly alert (protocol.md 7.7).
// Seq restarts at 1 when the client daemon restarts, so it is not a key.
type EgressEvent struct {
	ID         int64        `json:"id"`
	ClientID   string       `json:"-"`
	Seq        int64        `json:"seq"`
	Kind       string       `json:"kind"`
	Dst        string       `json:"dst"`
	DPort      int          `json:"dport"`
	Count      int64        `json:"count"`
	Duration   int64        `json:"duration"`
	At         time.Time    `json:"ts"`
	ReceivedAt time.Time    `json:"received_at"`
	Procs      []EgressProc `json:"procs,omitempty"`
}

// EgressProc is the process that opened a long connection.
type EgressProc struct {
	PID       int    `json:"pid"`
	PPID      int    `json:"ppid"`
	Name      string `json:"name"`
	Cmdline   string `json:"cmdline,omitempty"`
	Container string `json:"container,omitempty"`
}

// EgressFilter selects outbound alerts of one client. Times apply to ts.
type EgressFilter struct {
	Kind     string
	Dst      string
	From, To time.Time
	Limit    int
	Offset   int
}

// AddEgressEvents stores one egress_events message. dropped is the overflow
// count of this report; a zero count received within burst of the previous
// update is a later chunk and leaves the stored count unchanged.
func (s *Store) AddEgressEvents(ctx context.Context, clientID string, evs []EgressEvent, dropped int64, now time.Time, burst time.Duration) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	if err := insertEgressEvents(ctx, tx, clientID, evs); err != nil {
		return err
	}
	if err := noteEgressOverflow(ctx, tx, clientID, dropped, now, burst); err != nil {
		return err
	}
	return tx.Commit()
}

func insertEgressEvents(ctx context.Context, tx *sql.Tx, clientID string, evs []EgressEvent) error {
	const q = `INSERT INTO egress_events (client_id, seq, kind, dst, dport, count, duration, at, received_at, procs)
		VALUES (?,?,?,?,?,?,?,?,?,?)`
	for _, e := range evs {
		raw, err := encodeProcs(e.Procs)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, q, clientID, e.Seq, e.Kind, e.Dst, e.DPort, e.Count, e.Duration,
			e.At.Unix(), e.ReceivedAt.Unix(), raw)
		if err != nil {
			return err
		}
	}
	return nil
}

func encodeProcs(procs []EgressProc) (string, error) {
	if len(procs) == 0 {
		return "", nil
	}
	b, err := json.Marshal(procs)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeProcs(raw string) ([]EgressProc, error) {
	if raw == "" {
		return []EgressProc{}, nil
	}
	var procs []EgressProc
	if err := json.Unmarshal([]byte(raw), &procs); err != nil {
		return nil, err
	}
	if procs == nil {
		return []EgressProc{}, nil
	}
	return procs, nil
}

// noteEgressOverflow records the latest report's overflow count. A zero
// count inside burst is a continuation chunk and is ignored.
func noteEgressOverflow(ctx context.Context, tx *sql.Tx, clientID string, dropped int64, now time.Time, burst time.Duration) error {
	if dropped == 0 && burst > 0 {
		var prevAt int64
		err := tx.QueryRowContext(ctx, `SELECT at FROM egress_overflow WHERE client_id=?`, clientID).Scan(&prevAt)
		if err == nil && now.Sub(time.Unix(prevAt, 0)) < burst {
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO egress_overflow (client_id, dropped, at) VALUES (?,?,?)
		ON CONFLICT(client_id) DO UPDATE SET dropped=excluded.dropped, at=excluded.at`,
		clientID, dropped, now.Unix())
	return err
}

// EgressOverflow returns the latest report's overflow count. A missing row
// is a zero count at the zero time.
func (s *Store) EgressOverflow(ctx context.Context, clientID string) (int64, time.Time, error) {
	var dropped, at int64
	err := s.DB.QueryRowContext(ctx, `SELECT dropped, at FROM egress_overflow WHERE client_id=?`, clientID).Scan(&dropped, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, nil
	}
	if err != nil {
		return 0, time.Time{}, err
	}
	return dropped, ut(at), nil
}

func egressWhere(clientID string, f EgressFilter) (string, []any) {
	conds := []string{"client_id=?"}
	args := []any{clientID}
	add := func(c string, v any) { conds = append(conds, c); args = append(args, v) }
	if f.Kind != "" {
		add("kind=?", f.Kind)
	}
	if f.Dst != "" {
		add("dst=?", f.Dst)
	}
	if !f.From.IsZero() {
		add("at>=?", f.From.Unix())
	}
	if !f.To.IsZero() {
		add("at<=?", f.To.Unix())
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// QueryEgressEvents returns matching alerts newest first plus the total count.
func (s *Store) QueryEgressEvents(ctx context.Context, clientID string, f EgressFilter) ([]EgressEvent, int, error) {
	where, args := egressWhere(clientID, f)
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM egress_events`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, client_id, seq, kind, dst, dport, count, duration, at, received_at
		FROM egress_events`+where+` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, max(f.Offset, 0))...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, err := scanEgressEvents(rows)
	return out, total, err
}

func scanEgressEvents(rows *sql.Rows) ([]EgressEvent, error) {
	out := []EgressEvent{}
	for rows.Next() {
		var e EgressEvent
		var at, recv int64
		if err := rows.Scan(&e.ID, &e.ClientID, &e.Seq, &e.Kind, &e.Dst, &e.DPort, &e.Count, &e.Duration, &at, &recv); err != nil {
			return nil, err
		}
		e.At, e.ReceivedAt = ut(at), ut(recv)
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeEgressEvents deletes alerts and overflow marks older than t.
// It returns the number of alert rows removed.
func (s *Store) PurgeEgressEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM egress_events WHERE received_at<?`, before.Unix())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM egress_overflow WHERE at<?`, before.Unix()); err != nil {
		return 0, err
	}
	return n, nil
}
