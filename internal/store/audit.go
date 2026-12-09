package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type AuditLog struct {
	ID       int64           `json:"id"`
	TS       time.Time       `json:"ts"`
	Actor    string          `json:"actor"`
	ClientID string          `json:"client_id"`
	Action   string          `json:"action"`
	Detail   json.RawMessage `json:"detail"`
	OK       bool            `json:"ok"`
}

type AuditFilter struct {
	ClientID string
	Actor    string
	Action   string
	From, To time.Time
	Limit    int
	Offset   int
}

func (s *Store) InsertAudit(ctx context.Context, a *AuditLog) error {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO audit_logs (ts, actor, client_id, action, detail, ok) VALUES (?,?,?,?,?,?)`,
		a.TS.Unix(), a.Actor, a.ClientID, a.Action, orJSON(a.Detail, "{}"), b2i(a.OK))
	if err != nil {
		return err
	}
	a.ID, err = res.LastInsertId()
	return err
}

// QueryAudit returns matching rows newest first plus the total match count.
func (s *Store) QueryAudit(ctx context.Context, f AuditFilter) ([]AuditLog, int, error) {
	var conds []string
	var args []any
	add := func(c string, v any) { conds = append(conds, c); args = append(args, v) }
	if f.ClientID != "" {
		add("client_id=?", f.ClientID)
	}
	if f.Actor != "" {
		add("actor=?", f.Actor)
	}
	if f.Action != "" {
		add("action=?", f.Action)
	}
	if !f.From.IsZero() {
		add("ts>=?", f.From.Unix())
	}
	if !f.To.IsZero() {
		add("ts<=?", f.To.Unix())
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, ts, actor, client_id, action, detail, ok FROM audit_logs`+where+
		` ORDER BY ts DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, max(f.Offset, 0))...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditLog{}
	for rows.Next() {
		var a AuditLog
		var ts int64
		var detail string
		if err := rows.Scan(&a.ID, &ts, &a.Actor, &a.ClientID, &a.Action, &detail, &a.OK); err != nil {
			return nil, 0, err
		}
		a.TS, a.Detail = ut(ts), json.RawMessage(detail)
		out = append(out, a)
	}
	return out, total, rows.Err()
}
