package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Fields is a set of column updates for UpdateClientFields.
type Fields map[string]any

var clientUpdatable = map[string]bool{
	"mac": true, "approval": true, "approved_by": true, "approved_at": true, "client_ip": true,
	"machine_id": true, "hostname": true, "agent_version": true, "arch": true, "kernel": true, "interfaces": true,
	"capabilities": true, "protected_ports": true, "remote_addr": true, "remark": true,
	"self_service": true, "policy": true, "revision": true, "applied_revision": true, "acked_seq": true,
	"sync_error": true, "alert": true, "last_seen_at": true, "has_policy": true, "offline_reason": true,
	"commands": true, "metrics_interval_secs": true,
}

// UpdateClient rewrites every mutable column of c.
func (s *Store) UpdateClient(ctx context.Context, c *Client) error {
	cols := strings.Split(clientCols, ",")
	sets := make([]string, 0, len(cols)-1)
	for _, col := range cols[1:] {
		sets = append(sets, strings.TrimSpace(col)+"=?")
	}
	a := c.args()
	return affected(s.DB.ExecContext(ctx, `UPDATE clients SET `+strings.Join(sets, ", ")+` WHERE id=?`,
		append(a[1:], a[0])...))
}

// UpdateClientFields updates only the named columns, so concurrent writers
// touching different columns do not overwrite each other.
func (s *Store) UpdateClientFields(ctx context.Context, id string, f Fields) error {
	if len(f) == 0 {
		return nil
	}
	keys := make([]string, 0, len(f))
	for k := range f {
		if !clientUpdatable[k] {
			return fmt.Errorf("column %q is not updatable", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	sets := make([]string, len(keys))
	args := make([]any, 0, len(keys)+1)
	for i, k := range keys {
		sets[i] = k + "=?"
		args = append(args, normalize(f[k]))
	}
	args = append(args, id)
	return affected(s.DB.ExecContext(ctx, `UPDATE clients SET `+strings.Join(sets, ", ")+` WHERE id=?`, args...))
}

func normalize(v any) any {
	switch x := v.(type) {
	case bool:
		return b2i(x)
	case []byte:
		return string(x)
	case json.RawMessage:
		return string(x)
	case interface{ Unix() int64 }:
		return x.Unix()
	}
	return v
}

func (s *Store) ClientByID(ctx context.Context, id string) (*Client, error) {
	return scanClient(s.DB.QueryRowContext(ctx, `SELECT `+clientCols+` FROM clients WHERE id=?`, id))
}

// ClientByMAC returns the client identified by mac (lowercase, colon form).
func (s *Store) ClientByMAC(ctx context.Context, mac string) (*Client, error) {
	return scanClient(s.DB.QueryRowContext(ctx, `SELECT `+clientCols+` FROM clients WHERE mac=?`, mac))
}

// ClientByIP returns the most recently seen client that last used ip.
func (s *Store) ClientByIP(ctx context.Context, ip string) (*Client, error) {
	return scanClient(s.DB.QueryRowContext(ctx, `SELECT `+clientCols+` FROM clients WHERE client_ip=?
		ORDER BY last_seen_at DESC LIMIT 1`, ip))
}

// LegacyClientByIP returns a client created before MAC identification
// (empty mac) that used ip, so its MAC can be bound on the next hello.
func (s *Store) LegacyClientByIP(ctx context.Context, ip string) (*Client, error) {
	return scanClient(s.DB.QueryRowContext(ctx, `SELECT `+clientCols+` FROM clients WHERE client_ip=? AND mac=''
		LIMIT 1`, ip))
}

func (s *Store) ListClients(ctx context.Context) ([]Client, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+clientCols+` FROM clients ORDER BY client_ip`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Client
	for rows.Next() {
		c, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// DeleteClient removes the client, its applications (cascade), stats history,
// SSH events, sampled access events, outbound alerts, telemetry, host metrics
// and port listen times.
func (s *Store) DeleteClient(ctx context.Context, id string) error {
	for _, q := range []string{
		`DELETE FROM stats WHERE client_id=?`,
		`DELETE FROM ssh_events WHERE client_id=?`,
		`DELETE FROM access_events WHERE client_id=?`,
		`DELETE FROM access_overflow WHERE client_id=?`,
		`DELETE FROM egress_events WHERE client_id=?`,
		`DELETE FROM egress_overflow WHERE client_id=?`,
		`DELETE FROM sample_events WHERE client_id=?`,
		`DELETE FROM sample_overflow WHERE client_id=?`,
		`DELETE FROM session_ports WHERE client_id=?`,
		`DELETE FROM egress_summary WHERE client_id=?`,
		`DELETE FROM sampling_health WHERE client_id=?`,
		`DELETE FROM client_topology WHERE client_id=?`,
		`DELETE FROM port_listen WHERE client_id=?`,
		`DELETE FROM port_listen_baseline WHERE client_id=?`,
		`DELETE FROM host_metrics WHERE client_id=?`,
	} {
		if _, err := s.DB.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return affected(s.DB.ExecContext(ctx, `DELETE FROM clients WHERE id=?`, id))
}
