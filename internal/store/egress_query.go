package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// LongConnGroup sums long-connection alerts for one machine and destination.
// Duration is the sum of each alert's reported length, not one live timer.
type LongConnGroup struct {
	ClientID string       `json:"client_id"`
	Hostname string       `json:"hostname"`
	Remark   string       `json:"remark"`
	ClientIP string       `json:"client_ip"`
	Dst      string       `json:"dst"`
	DPort    int          `json:"dport"`
	Duration int64        `json:"duration"`
	Count    int64        `json:"count"`
	At       time.Time    `json:"ts"`
	Procs    []EgressProc `json:"procs"`
}

// EgressHit is one raw alert plus the machine it came from.
type EgressHit struct {
	ID         int64     `json:"id"`
	ClientID   string    `json:"client_id"`
	Hostname   string    `json:"hostname"`
	Remark     string    `json:"remark"`
	ClientIP   string    `json:"client_ip"`
	Seq        int64     `json:"seq"`
	Kind       string    `json:"kind"`
	Dst        string    `json:"dst"`
	DPort      int       `json:"dport"`
	Count      int64     `json:"count"`
	Duration   int64     `json:"duration"`
	At         time.Time `json:"ts"`
	ReceivedAt time.Time `json:"received_at"`
}

func egressClause(clientID string, f EgressFilter, fixed string) (string, []any) {
	conds := []string{}
	args := []any{}
	add := func(c string, v any) { conds = append(conds, c); args = append(args, v) }
	if fixed != "" {
		conds = append(conds, fixed)
	}
	if clientID != "" {
		add("e.client_id=?", clientID)
	}
	if f.Kind != "" {
		add("e.kind=?", f.Kind)
	}
	if f.Dst != "" {
		add("e.dst=?", f.Dst)
	}
	if !f.From.IsZero() {
		add("e.at>=?", f.From.Unix())
	}
	if !f.To.IsZero() {
		add("e.at<=?", f.To.Unix())
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func clampPage(limit, offset int) (int, int) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// QueryLongConns groups long_conn alerts by machine, destination IP and port.
// clientID empty selects every machine. Kind on the filter is ignored.
func (s *Store) QueryLongConns(ctx context.Context, clientID string, f EgressFilter) ([]LongConnGroup, int, error) {
	f.Kind = ""
	where, args := egressClause(clientID, f, "e.kind='long_conn'")
	var total int
	countQ := `SELECT COUNT(*) FROM (SELECT e.client_id FROM egress_events e` + where +
		` GROUP BY e.client_id, e.dst, e.dport) AS g`
	if err := s.DB.QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := clampPage(f.Limit, f.Offset)
	q := `SELECT g.client_id, g.hostname, g.remark, g.client_ip, g.dst, g.dport, g.duration, g.cnt, g.at, p.procs
		FROM (
			SELECT e.client_id, c.hostname, c.remark, c.client_ip, e.dst, e.dport,
				SUM(e.duration) AS duration, COUNT(*) AS cnt, MAX(e.at) AS at
			FROM egress_events e JOIN clients c ON c.id = e.client_id` + where + `
			GROUP BY e.client_id, e.dst, e.dport
		) g
		LEFT JOIN egress_events p ON p.id = (
			SELECT id FROM egress_events
			WHERE client_id=g.client_id AND dst=g.dst AND dport=g.dport AND kind='long_conn' AND at=g.at
			ORDER BY id DESC LIMIT 1
		)
		ORDER BY g.at DESC, g.client_id, g.dst, g.dport LIMIT ? OFFSET ?`
	rows, err := s.DB.QueryContext(ctx, q, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, err := scanLongConns(rows)
	return out, total, err
}

func scanLongConns(rows *sql.Rows) ([]LongConnGroup, error) {
	out := []LongConnGroup{}
	for rows.Next() {
		var g LongConnGroup
		var at int64
		var procs sql.NullString
		if err := rows.Scan(&g.ClientID, &g.Hostname, &g.Remark, &g.ClientIP, &g.Dst, &g.DPort, &g.Duration, &g.Count, &at, &procs); err != nil {
			return nil, err
		}
		g.At = ut(at)
		decoded, err := decodeProcs(procs.String)
		if err != nil {
			return nil, err
		}
		g.Procs = decoded
		out = append(out, g)
	}
	return out, rows.Err()
}

// QueryEgressFeed returns raw alerts across machines, newest first.
// clientID empty selects every machine.
func (s *Store) QueryEgressFeed(ctx context.Context, clientID string, f EgressFilter) ([]EgressHit, int, error) {
	where, args := egressClause(clientID, f, "")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM egress_events e`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := clampPage(f.Limit, f.Offset)
	q := `SELECT e.id, e.client_id, c.hostname, c.remark, c.client_ip, e.seq, e.kind, e.dst, e.dport,
		e.count, e.duration, e.at, e.received_at
		FROM egress_events e JOIN clients c ON c.id = e.client_id` + where +
		` ORDER BY e.at DESC, e.id DESC LIMIT ? OFFSET ?`
	rows, err := s.DB.QueryContext(ctx, q, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out, err := scanEgressHits(rows)
	return out, total, err
}

func scanEgressHits(rows *sql.Rows) ([]EgressHit, error) {
	out := []EgressHit{}
	for rows.Next() {
		var e EgressHit
		var at, recv int64
		err := rows.Scan(&e.ID, &e.ClientID, &e.Hostname, &e.Remark, &e.ClientIP, &e.Seq, &e.Kind, &e.Dst, &e.DPort,
			&e.Count, &e.Duration, &at, &recv)
		if err != nil {
			return nil, err
		}
		e.At, e.ReceivedAt = ut(at), ut(recv)
		out = append(out, e)
	}
	return out, rows.Err()
}
