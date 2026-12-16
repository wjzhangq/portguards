package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"time"
)

// Approval states of a client (protocol.md 3).
const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalRejected = "rejected"
)

// Client is one row of the clients table. JSON columns are kept raw.
type Client struct {
	ID              string          `json:"client_id"`
	MAC             string          `json:"mac"`
	Approval        string          `json:"approval"`
	ApprovedBy      string          `json:"approved_by"`
	ApprovedAt      time.Time       `json:"approved_at"`
	ClientIP        string          `json:"client_ip"`
	MachineID       string          `json:"machine_id"`
	Hostname        string          `json:"hostname"`
	AgentVersion    string          `json:"agent_version"`
	Arch            string          `json:"arch"`
	Kernel          string          `json:"kernel"`
	Interfaces      json.RawMessage `json:"interfaces"`
	Capabilities    json.RawMessage `json:"capabilities"`
	ProtectedPorts  json.RawMessage `json:"protected_ports"`
	RemoteAddr      string          `json:"remote_addr"`
	Remark          string          `json:"remark"`
	SelfService     bool            `json:"self_service"`
	Policy          json.RawMessage `json:"policy"`
	HasPolicy       bool            `json:"has_policy"`
	Revision        int64           `json:"revision"`
	AppliedRevision int64           `json:"applied_revision"`
	AckedSeq        int64           `json:"acked_seq"`
	SSHAckedSeq     int64           `json:"ssh_acked_seq"`
	SSHDropped      int64           `json:"ssh_dropped"`
	SyncError       string          `json:"sync_error"`
	Alert           string          `json:"alert"`
	OfflineReason   string          `json:"offline_reason"`
	CreatedAt       time.Time       `json:"created_at"`
	LastSeenAt      time.Time       `json:"last_seen_at"`
	// Commands is the last hello.commands array. Nil means the field was absent.
	Commands json.RawMessage `json:"commands"`
	// MetricsIntervalSecs is the host-metrics push interval: 0, 300, or 3600.
	MetricsIntervalSecs int `json:"metrics_interval_secs"`
}

const clientCols = `id, mac, approval, approved_by, approved_at, client_ip, machine_id, hostname, agent_version, arch,
	kernel, interfaces, capabilities, protected_ports, remote_addr, remark, self_service, policy, has_policy,
	revision, applied_revision, acked_seq, ssh_acked_seq, ssh_dropped, sync_error, alert, offline_reason,
	created_at, last_seen_at, commands, metrics_interval_secs`

func scanClient(r scanner) (*Client, error) {
	var c Client
	var ifs, caps, pp, pol string
	var created int64
	var approved, seen sql.NullInt64
	var commands sql.NullString
	if err := r.Scan(&c.ID, &c.MAC, &c.Approval, &c.ApprovedBy, &approved, &c.ClientIP, &c.MachineID, &c.Hostname,
		&c.AgentVersion, &c.Arch, &c.Kernel, &ifs, &caps, &pp, &c.RemoteAddr, &c.Remark, &c.SelfService, &pol, &c.HasPolicy,
		&c.Revision, &c.AppliedRevision, &c.AckedSeq, &c.SSHAckedSeq, &c.SSHDropped, &c.SyncError, &c.Alert,
		&c.OfflineReason, &created, &seen, &commands, &c.MetricsIntervalSecs); err != nil {
		return nil, mapErr(err)
	}
	c.Interfaces, c.Capabilities, c.ProtectedPorts, c.Policy = []byte(ifs), []byte(caps), []byte(pp), []byte(pol)
	if commands.Valid {
		c.Commands = json.RawMessage(commands.String)
	}
	c.ApprovedAt, c.CreatedAt, c.LastSeenAt = tn(approved), ut(created), tn(seen)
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

// CreateClient inserts c, assigning ID and CreatedAt when empty. An empty
// Approval is stored as pending.
func (s *Store) CreateClient(ctx context.Context, c *Client) error {
	if c.ID == "" {
		c.ID = NewClientID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().Truncate(time.Second)
	}
	if c.Approval == "" {
		c.Approval = ApprovalPending
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO clients (`+clientCols+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, c.args()...)
	return mapErr(err)
}

// args lists the column values in clientCols order.
func (c *Client) args() []any {
	return []any{c.ID, c.MAC, c.Approval, c.ApprovedBy, nt(c.ApprovedAt), c.ClientIP, c.MachineID, c.Hostname,
		c.AgentVersion, c.Arch, c.Kernel, orJSON(c.Interfaces, "[]"), orJSON(c.Capabilities, "{}"),
		orJSON(c.ProtectedPorts, "[]"), c.RemoteAddr, c.Remark, b2i(c.SelfService), orJSON(c.Policy, "{}"),
		b2i(c.HasPolicy), c.Revision, c.AppliedRevision, c.AckedSeq, c.SSHAckedSeq, c.SSHDropped, c.SyncError,
		c.Alert, c.OfflineReason, c.CreatedAt.Unix(), nt(c.LastSeenAt), commandsArg(c.Commands),
		c.MetricsIntervalSecs}
}

// commandsArg stores NULL when hello omitted commands.
func commandsArg(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}
