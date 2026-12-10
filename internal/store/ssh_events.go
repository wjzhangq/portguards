package store

import (
	"context"
	"strings"
	"time"
)

// SSHEvent is one SSH login attempt reported by a client (protocol.md 7.5).
type SSHEvent struct {
	ID             int64     `json:"id"`
	ClientID       string    `json:"client_id"`
	Seq            int64     `json:"seq"`
	At             time.Time `json:"at"`
	Result         string    `json:"result"`
	User           string    `json:"user"`
	SrcIP          string    `json:"src_ip"`
	SrcPort        int       `json:"src_port"`
	Method         string    `json:"method"`
	KeyFingerprint string    `json:"key_fingerprint"`
	Reason         string    `json:"reason"`
	SSHDPid        int       `json:"sshd_pid"`
	ReceivedAt     time.Time `json:"received_at"`
}

// SSHFilter selects SSH events of one client.
type SSHFilter struct {
	Result   string
	User     string
	SrcIP    string
	From, To time.Time
	Limit    int
	Offset   int
}

// AddSSHEvents stores a batch in one transaction. Retransmitted events are
// ignored. ackedSeq raises clients.ssh_acked_seq (never lowers it) and
// dropped is added to clients.ssh_dropped.
func (s *Store) AddSSHEvents(ctx context.Context, clientID string, evs []SSHEvent, ackedSeq, dropped int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range evs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ssh_events (client_id, seq, at, result, user, src_ip,
			src_port, method, key_fingerprint, reason, sshd_pid, received_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			clientID, e.Seq, e.At.Unix(), e.Result, e.User, e.SrcIP, e.SrcPort, e.Method, e.KeyFingerprint, e.Reason,
			e.SSHDPid, e.ReceivedAt.Unix()); err != nil {
			return err
		}
	}
	if err := affected(tx.ExecContext(ctx, `UPDATE clients SET ssh_acked_seq=MAX(ssh_acked_seq, ?),
		ssh_dropped=ssh_dropped+? WHERE id=?`, ackedSeq, dropped, clientID)); err != nil {
		return err
	}
	return tx.Commit()
}

// QuerySSHEvents returns matching events newest first plus the total count.
func (s *Store) QuerySSHEvents(ctx context.Context, clientID string, f SSHFilter) ([]SSHEvent, int, error) {
	conds := []string{"client_id=?"}
	args := []any{clientID}
	add := func(c string, v any) { conds = append(conds, c); args = append(args, v) }
	if f.Result != "" {
		add("result=?", f.Result)
	}
	if f.User != "" {
		add("user=?", f.User)
	}
	if f.SrcIP != "" {
		add("src_ip=?", f.SrcIP)
	}
	if !f.From.IsZero() {
		add("at>=?", f.From.Unix())
	}
	if !f.To.IsZero() {
		add("at<=?", f.To.Unix())
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ssh_events`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, client_id, seq, at, result, user, src_ip, src_port, method,
		key_fingerprint, reason, sshd_pid, received_at FROM ssh_events`+where+
		` ORDER BY at DESC, seq DESC LIMIT ? OFFSET ?`, append(args, limit, max(f.Offset, 0))...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []SSHEvent{}
	for rows.Next() {
		var e SSHEvent
		var at, recv int64
		if err := rows.Scan(&e.ID, &e.ClientID, &e.Seq, &at, &e.Result, &e.User, &e.SrcIP, &e.SrcPort, &e.Method,
			&e.KeyFingerprint, &e.Reason, &e.SSHDPid, &recv); err != nil {
			return nil, 0, err
		}
		e.At, e.ReceivedAt = ut(at), ut(recv)
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// PurgeSSHEvents deletes events received before t.
func (s *Store) PurgeSSHEvents(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM ssh_events WHERE received_at<?`, before.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
