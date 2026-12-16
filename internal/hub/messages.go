// Package hub implements the server side of the portguard WebSocket
// protocol (protocol.md v1): handshake, op merge, sync and commands.
package hub

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"
)

const ProtocolVersion = 1

// Close codes (protocol.md 4.4).
const (
	CloseHelloTimeout  = 4001
	CloseReplaced      = 4003
	CloseRevoked       = 4004 // approval revoked or client deleted during the session
	CloseUnsupported   = 4008
	CloseHeartbeat     = 4009
	CloseRejected      = 4011
	MaxFrameBytes      = 1 << 20
	defaultStatsPeriod = 60
)

// Envelope is the common message wrapper (protocol.md 2).
type Envelope struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	ReplyTo string          `json:"reply_to,omitempty"`
	TS      string          `json:"ts"`
	Data    json.RawMessage `json:"data"`
}

type Hello struct {
	Protocol       int             `json:"protocol"`
	AgentVersion   string          `json:"agent_version"`
	Hostname       string          `json:"hostname"`
	MAC            string          `json:"mac"`
	ClientIP       string          `json:"client_ip"`
	Interfaces     json.RawMessage `json:"interfaces"`
	MachineID      string          `json:"machine_id"`
	BootID         string          `json:"boot_id"`
	Kernel         string          `json:"kernel"`
	Revision       int64           `json:"revision"`
	LastSeq        int64           `json:"last_seq"`
	SSHLastSeq     int64           `json:"ssh_last_seq"`
	Capabilities   json.RawMessage `json:"capabilities"`
	ProtectedPorts []int           `json:"protected_ports"`
	Arch           string          `json:"arch,omitempty"`
	// Commands is nil when hello omitted the field (baseline set). An empty
	// slice means the client accepts no remote commands.
	Commands *[]string `json:"commands"`
	// GatewayMACs and DockerNets are nil when hello omitted them. An empty
	// array is a real report and replaces the stored side.
	GatewayMACs json.RawMessage `json:"gateway_macs"`
	DockerNets  json.RawMessage `json:"docker_nets"`
}

// upgradeCmd is a cmd whose command is upgrade (protocol.md 8.6).
// It carries no revision.
type upgradeCmd struct {
	Cmd      string      `json:"cmd"`
	Operator string      `json:"operator,omitempty"`
	Args     upgradeArgs `json:"args"`
}

// upgradeArgs is the upgrade command payload.
type upgradeArgs struct {
	UpgradeID string `json:"upgrade_id"`
	Version   string `json:"version"`
	Arch      string `json:"arch"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	Force     bool   `json:"force"`
}

// upgradeAck is the immediate cmd_result for an upgrade command.
type upgradeAck struct {
	OK     bool            `json:"ok"`
	Error  *ErrorObj       `json:"error,omitempty"`
	Result *upgradeAckBody `json:"result,omitempty"`
}

type upgradeAckBody struct {
	State     string `json:"state"`
	UpgradeID string `json:"upgrade_id"`
}

// upgradeEvent is an upgrade progress or terminal event (protocol.md 7.3, 8.6).
type upgradeEvent struct {
	Event     string `json:"event"`
	Reason    string `json:"reason,omitempty"`
	UpgradeID string `json:"upgrade_id,omitempty"`
	Stage     string `json:"stage,omitempty"`
	Error     string `json:"error,omitempty"`
}

// upgradeCapability returns capabilities.upgrade, or nil when absent.
func upgradeCapability(raw json.RawMessage) *bool {
	var caps struct {
		Upgrade *bool `json:"upgrade"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &caps) != nil {
		return nil
	}
	return caps.Upgrade
}

type Welcome struct {
	Protocol            int    `json:"protocol"`
	ClientID            string `json:"client_id"`
	AckedSeq            int64  `json:"acked_seq"`
	SSHAckedSeq         int64  `json:"ssh_acked_seq"`
	StatsIntervalSecs   int    `json:"stats_interval_secs"`
	MetricsIntervalSecs int    `json:"metrics_interval_secs"`
	SnapshotRequired    bool   `json:"snapshot_required,omitempty"`
}

// Pending answers the hello of a MAC that is not approved (protocol.md 3.3).
type Pending struct {
	ClientID string `json:"client_id"`
	Status   string `json:"status"`
	Message  string `json:"message"`
}

type Op struct {
	Seq          int64           `json:"seq"`
	At           string          `json:"at"`
	Source       string          `json:"source"`
	User         *string         `json:"user"`
	BaseRevision int64           `json:"base_revision"`
	Request      json.RawMessage `json:"request,omitempty"`
	ExpiresAt    *time.Time      `json:"expires_at,omitempty"`
	Policy       json.RawMessage `json:"policy,omitempty"`
}

type OpResult struct {
	Seq      int64  `json:"seq"`
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason,omitempty"`
}

type OpAck struct {
	AckedSeq int64      `json:"acked_seq"`
	Revision int64      `json:"revision"`
	Results  []OpResult `json:"results"`
}

type SyncMsg struct {
	Revision int64           `json:"revision"`
	Policy   json.RawMessage `json:"policy"`
}

// Result is the body of sync_result and cmd_result.
type Result struct {
	OK       bool            `json:"ok"`
	Revision int64           `json:"revision"`
	Error    *ErrorObj       `json:"error,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
	Messages []string        `json:"messages,omitempty"`
	Result   json.RawMessage `json:"result,omitempty"`
}

type ErrorObj struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	Supported      []int  `json:"supported,omitempty"`
	RetryAfterSecs int    `json:"retry_after_secs,omitempty"`
}

func (e *ErrorObj) Error() string { return e.Code + ": " + e.Message }

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// ProcRow describes one listening process (protocol.md 7.4, 8.5).
type ProcRow struct {
	Port      int     `json:"port"`
	Proto     string  `json:"proto"`
	Pid       int     `json:"pid"`
	PPid      int     `json:"ppid"`
	Name      string  `json:"name"`
	Cmdline   string  `json:"cmdline"`
	Container *string `json:"container"`
	ViaProxy  bool    `json:"via_proxy"`
}

// maxProcRows is the row limit of a procs_report (protocol.md 7.4).
const maxProcRows = 1024

// ProcsReport is the body of a procs_report message (protocol.md 7.4).
type ProcsReport struct {
	Procs     []ProcRow `json:"procs"`
	Truncated bool      `json:"truncated"`
}

// SSHEvent is one SSH login attempt (protocol.md 7.5).
type SSHEvent struct {
	Seq            int64  `json:"seq"`
	At             string `json:"at"`
	Result         string `json:"result"`
	User           string `json:"user"`
	SrcIP          string `json:"src_ip"`
	SrcPort        int    `json:"src_port"`
	Method         string `json:"method"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
	Reason         string `json:"reason,omitempty"`
	SSHDPid        int    `json:"sshd_pid"`
}

// SSHEvents is the body of an ssh_events message.
type SSHEvents struct {
	Dropped int64      `json:"dropped"`
	Events  []SSHEvent `json:"events"`
}

// SSHAck is the body of an ssh_ack message.
type SSHAck struct {
	AckedSeq int64 `json:"acked_seq"`
}

// AccessEvent is one sampled source in an access_events batch (protocol.md 7.6).
type AccessEvent struct {
	Port       int    `json:"port"`
	Kind       string `json:"kind"`
	IP         string `json:"ip"`
	MAC        string `json:"mac,omitempty"`
	Samples    int64  `json:"samples"`
	SampleRate int64  `json:"sample_rate"`
	FirstSeen  string `json:"first_seen"`
	LastSeen   string `json:"last_seen"`
}

// AccessEvents is the body of an access_events message. There is no reply.
type AccessEvents struct {
	Dropped int64         `json:"dropped"`
	Events  []AccessEvent `json:"events"`
}

// EgressProc is a process that opened a long connection (protocol.md 7.7).
type EgressProc struct {
	PID       int    `json:"pid"`
	PPID      int    `json:"ppid"`
	Name      string `json:"name"`
	Cmdline   string `json:"cmdline"`
	Container string `json:"container,omitempty"`
}

// EgressEvent is one outbound anomaly alert (protocol.md 7.7).
type EgressEvent struct {
	Seq      int64        `json:"seq"`
	Kind     string       `json:"kind"`
	Dst      string       `json:"dst"`
	DPort    int          `json:"dport"`
	Count    int64        `json:"count"`
	Duration int64        `json:"duration"`
	Procs    []EgressProc `json:"procs,omitempty"`
	TS       string       `json:"ts"`
}

// EgressEvents is the body of an egress_events message. There is no reply.
type EgressEvents struct {
	Dropped int64         `json:"dropped"`
	Events  []EgressEvent `json:"events"`
}

// SampleEvent is one monitor-sample delta (protocol.md 7.8).
type SampleEvent struct {
	Port        int    `json:"port"`
	IP          string `json:"ip"`
	MAC         string `json:"mac,omitempty"`
	Count       int64  `json:"count"`
	Blacklisted int64  `json:"blacklisted"`
	FirstSeen   string `json:"first_seen"`
	LastSeen    string `json:"last_seen"`
}

// SamplesEvents is the body of a samples_events message. There is no reply.
type SamplesEvents struct {
	Dropped int64         `json:"dropped"`
	Events  []SampleEvent `json:"events"`
}

// SessionPort is one listening port in a sessions_report (protocol.md 7.9).
type SessionPort struct {
	Port           int   `json:"port"`
	TCPEstablished int64 `json:"tcp_established"`
	UDP            int64 `json:"udp"`
	Sources        int64 `json:"sources"`
}

// EgressDport is one destination port in an egress_summary.
type EgressDport struct {
	DPort       int   `json:"dport"`
	NewTCP      int64 `json:"new_tcp"`
	NewUDP      int64 `json:"new_udp"`
	Established int64 `json:"established"`
}

// EgressSummary is the body of an egress_summary message (protocol.md 7.10).
type EgressSummary struct {
	IntervalSecs int64         `json:"interval_secs"`
	NewTCP       int64         `json:"new_tcp"`
	NewUDP       int64         `json:"new_udp"`
	Established  int64         `json:"established"`
	ByDPort      []EgressDport `json:"by_dport"`
}

// SamplingHealth is the body of a sampling_health message (protocol.md 7.11).
type SamplingHealth struct {
	Available           bool  `json:"available"`
	NflogGroup          *int  `json:"nflog_group"`
	AccessRate          int64 `json:"access_rate"`
	AccessEventsEnabled bool  `json:"access_events_enabled"`
	Overruns            int64 `json:"overruns"`
}
