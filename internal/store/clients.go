package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"time"
)

// Client is one row of the clients table. JSON columns are kept raw.
type Client struct {
	ID              string          `json:"client_id"`
	ClientIP        string          `json:"client_ip"`
	MachineID       string          `json:"machine_id"`
	Hostname        string          `json:"hostname"`
	AgentVersion    string          `json:"agent_version"`
	Kernel          string          `json:"kernel"`
	Interfaces      json.RawMessage `json:"interfaces"`
	Capabilities    json.RawMessage `json:"capabilities"`
	ProtectedPorts  json.RawMessage `json:"protected_ports"`
	TokenID         int64           `json:"token_id"`
	RemoteAddr      string          `json:"remote_addr"`
	Remark          string          `json:"remark"`
	SelfService     bool            `json:"self_service"`
	Policy          json.RawMessage `json:"policy"`
	HasPolicy       bool            `json:"has_policy"`
	Revision        int64           `json:"revision"`
	AppliedRevision int64           `json:"applied_revision"`
	AckedSeq        int64           `json:"acked_seq"`
	SyncError       string          `json:"sync_error"`
	Alert           string          `json:"alert"`
	OfflineReason   string          `json:"offline_reason"`
	CreatedAt       time.Time       `json:"created_at"`
	LastSeenAt      time.Time       `json:"last_seen_at"`
}

const clientCols = `id, client_ip, machine_id, hostname, agent_version, kernel, interfaces, capabilities,
	protected_ports, token_id, remote_addr, remark, self_service, policy, revision, applied_revision,
	acked_seq, sync_error, alert, created_at, last_seen_at, has_policy, offline_reason`

func scanClient(r scanner) (*Client, error) {
	var c Client
	var ifs, caps, pp, pol string
	var created int64
	var seen sql.NullInt64
	if err := r.Scan(&c.ID, &c.ClientIP, &c.MachineID, &c.Hostname, &c.AgentVersion, &c.Kernel, &ifs, &caps,
		&pp, &c.TokenID, &c.RemoteAddr, &c.Remark, &c.SelfService, &pol, &c.Revision, &c.AppliedRevision,
		&c.AckedSeq, &c.SyncError, &c.Alert, &created, &seen, &c.HasPolicy, &c.OfflineReason); err != nil {
		return nil, mapErr(err)
	}
	c.Interfaces, c.Capabilities, c.ProtectedPorts, c.Policy = []byte(ifs), []byte(caps), []byte(pp), []byte(pol)
	c.CreatedAt, c.LastSeenAt = ut(created), tn(seen)
	return &c, nil
}

func orJSON(b []byte, def string) string {
	if len(b) == 0 {
		return def
	}
	return string(b)
}

const idAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewClientID returns a random identifier like "agt_7Hk2...".
func NewClientID() string {
	b := make([]byte, 12)
	rand.Read(b)
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return "agt_" + string(b)
}

// CreateClient inserts c, assigning ID and CreatedAt when empty.
func (s *Store) CreateClient(ctx context.Context, c *Client) error {
	if c.ID == "" {
		c.ID = NewClientID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().Truncate(time.Second)
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO clients (`+clientCols+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, c.args()...)
	return mapErr(err)
}

func (c *Client) args() []any {
	return []any{c.ID, c.ClientIP, c.MachineID, c.Hostname, c.AgentVersion, c.Kernel,
		orJSON(c.Interfaces, "[]"), orJSON(c.Capabilities, "{}"), orJSON(c.ProtectedPorts, "[]"),
		c.TokenID, c.RemoteAddr, c.Remark, b2i(c.SelfService), orJSON(c.Policy, "{}"), c.Revision,
		c.AppliedRevision, c.AckedSeq, c.SyncError, c.Alert, c.CreatedAt.Unix(), nt(c.LastSeenAt), b2i(c.HasPolicy), c.OfflineReason}
}
