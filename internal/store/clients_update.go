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
	"machine_id": true, "hostname": true, "agent_version": true, "kernel": true, "interfaces": true,
	"capabilities": true, "protected_ports": true, "token_id": true, "remote_addr": true, "remark": true,
	"self_service": true, "policy": true, "revision": true, "applied_revision": true, "acked_seq": true,
	"sync_error": true, "alert": true, "last_seen_at": true, "has_policy": true, "offline_reason": true,
}

// UpdateClient rewrites every mutable column of c.
func (s *Store) UpdateClient(ctx context.Context, c *Client) error {
	a := c.args()
	return affected(s.DB.ExecContext(ctx, `UPDATE clients SET client_ip=?, machine_id=?, hostname=?, agent_version=?,
		kernel=?, interfaces=?, capabilities=?, protected_ports=?, token_id=?, remote_addr=?, remark=?,
		self_service=?, policy=?, revision=?, applied_revision=?, acked_seq=?, sync_error=?, alert=?,
		created_at=?, last_seen_at=?, has_policy=?, offline_reason=? WHERE id=?`, append(a[1:], a[0])...))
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

func (s *Store) ClientByIP(ctx context.Context, ip string) (*Client, error) {
	return scanClient(s.DB.QueryRowContext(ctx, `SELECT `+clientCols+` FROM clients WHERE client_ip=?`, ip))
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

// DeleteClient removes the client, its applications (cascade) and stats history.
func (s *Store) DeleteClient(ctx context.Context, id string) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM stats WHERE client_id=?`, id); err != nil {
		return err
	}
	return affected(s.DB.ExecContext(ctx, `DELETE FROM clients WHERE id=?`, id))
}

// CountClientsByToken returns token_id -> number of clients last seen with it.
func (s *Store) CountClientsByToken(ctx context.Context) (map[int64]int, error) {
	return countBy[int64](ctx, s, `SELECT token_id, COUNT(*) FROM clients GROUP BY token_id`)
}
