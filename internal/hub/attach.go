package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
)

// phase is the worker's view of where the session is (protocol.md 3, 4.3).
type phase struct {
	snapshot bool  // waiting for the first-join snapshot op
	catchUp  bool  // waiting for ops up to target before the first sync
	target   int64 // hello.last_seq
	syncDue  bool  // the post-handshake sync has not been sent yet
}

func (p *phase) waiting() bool { return p.snapshot || p.catchUp }

const emptyPolicy = `{"default_mode":"allow","ports":[]}`

// admit finds or creates the client row of hello.mac, records what the
// client reported and makes the connection reachable by client id. The
// returned row tells whether the client is approved.
func (h *Hub) admit(c *Conn) (*store.Client, error) {
	ctx := context.Background()
	now := h.now()
	row, err := h.findOrCreate(ctx, c, now)
	if err != nil {
		return nil, err
	}
	// The lock orders admit against SetApproval: a decision made after this
	// point finds the connection in byID and is delivered through decision.
	unlock, err := h.lock(c.ctx, row.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if row, err = h.st.ClientByID(ctx, row.ID); err != nil {
		return nil, err
	}
	h.checkIdentity(ctx, row, c.hello)
	fillFromHello(row, c, now)
	if err := h.st.UpdateClient(ctx, row); err != nil {
		return nil, err
	}
	if err := h.st.ApplyTopology(ctx, row.ID, c.hello.GatewayMACs, c.hello.DockerNets, now); err != nil {
		return nil, err
	}
	c.clientID = row.ID
	h.mu.Lock()
	if h.byMAC[c.hello.MAC] == c {
		h.byID[row.ID] = c
	}
	h.mu.Unlock()
	return row, nil
}

// findOrCreate looks the client up by MAC. A client created before MAC
// identification is adopted by client_ip; otherwise a pending row is made.
func (h *Hub) findOrCreate(ctx context.Context, c *Conn, now time.Time) (*store.Client, error) {
	hl := c.hello
	row, err := h.st.ClientByMAC(ctx, hl.MAC)
	if !errors.Is(err, store.ErrNotFound) {
		return row, err
	}
	if row, err = h.st.LegacyClientByIP(ctx, hl.ClientIP); err == nil {
		if err := h.st.UpdateClientFields(ctx, row.ID, store.Fields{"mac": hl.MAC}); err != nil {
			return nil, err
		}
		h.audit.Log(ctx, audit.Entry{Actor: audit.ClientActor(hl.MAC), ClientID: row.ID, Action: "client_mac_bound",
			Detail: map[string]string{"client_ip": hl.ClientIP, "mac": hl.MAC}, OK: true})
		return row, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	row = &store.Client{MAC: hl.MAC, Approval: store.ApprovalPending, Policy: []byte(emptyPolicy),
		Revision: hl.Revision, AppliedRevision: hl.Revision, AckedSeq: hl.LastSeq}
	fillFromHello(row, c, now)
	if err := h.st.CreateClient(ctx, row); errors.Is(err, store.ErrConflict) {
		return h.st.ClientByMAC(ctx, hl.MAC) // a concurrent hello created it
	} else if err != nil {
		return nil, err
	}
	h.audit.Log(ctx, audit.Entry{Actor: audit.ClientActor(hl.MAC), ClientID: row.ID, Action: "client_registered",
		Detail: map[string]string{"client_ip": hl.ClientIP, "hostname": hl.Hostname, "machine_id": hl.MachineID},
		OK:     true})
	return row, nil
}

// checkIdentity flags a MAC whose machine_id or hostname changed, which may
// mean another machine is using it (protocol.md 9).
func (h *Hub) checkIdentity(ctx context.Context, row *store.Client, hl Hello) {
	changed := map[string]string{}
	if row.MachineID != "" && row.MachineID != hl.MachineID {
		changed["machine_id"] = row.MachineID + " -> " + hl.MachineID
	}
	if row.Hostname != "" && row.Hostname != hl.Hostname {
		changed["hostname"] = row.Hostname + " -> " + hl.Hostname
	}
	if len(changed) == 0 {
		return
	}
	h.audit.Log(ctx, audit.Entry{Actor: audit.ClientActor(hl.MAC), ClientID: row.ID, Action: "identity_changed",
		Detail: changed, OK: true})
	msg := "身份变化："
	for _, k := range []string{"machine_id", "hostname"} {
		if v, ok := changed[k]; ok {
			msg += fmt.Sprintf("%s %s；", k, v)
		}
	}
	row.Alert = msg + "请核对是否为同一台机器"
}

// errNotApproved means the approval changed between admit and attach; the
// connection has already been closed.
var errNotApproved = errors.New("client is no longer approved")

// attach sends welcome to an approved client and returns the initial phase.
func (h *Hub) attach(c *Conn) (*phase, error) {
	ctx := context.Background()
	hl := c.hello
	unlock, err := h.lock(c.ctx, c.clientID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	row, err := h.st.ClientByID(ctx, c.clientID)
	if err != nil {
		return nil, err
	}
	switch row.Approval {
	case store.ApprovalRejected:
		c.reject("")
		return nil, errNotApproved
	case store.ApprovalPending:
		c.SetOfflineReason("approval revoked")
		c.closeWith(CloseRevoked, "approval revoked")
		return nil, errNotApproved
	}
	ph := &phase{}
	switch {
	case !row.HasPolicy:
		// first join, or the previous snapshot never arrived
		ph.snapshot = true
		row.AckedSeq = hl.LastSeq
	case hl.LastSeq < row.AckedSeq:
		// the client's op log restarted (e.g. reinstalled); accept its numbering
		row.AckedSeq = hl.LastSeq
	case hl.LastSeq > row.AckedSeq:
		ph.catchUp, ph.target = true, hl.LastSeq
	}
	if hl.SSHLastSeq < row.SSHAckedSeq {
		row.SSHAckedSeq = hl.SSHLastSeq // the SSH event log restarted too
	}
	row.AppliedRevision = hl.Revision
	if err := h.st.UpdateClient(ctx, row); err != nil {
		return nil, err
	}
	c.admitted.Store(true)
	_, err = c.send("welcome", c.helloID, Welcome{Protocol: ProtocolVersion, ClientID: row.ID, AckedSeq: row.AckedSeq,
		SSHAckedSeq: row.SSHAckedSeq, StatsIntervalSecs: h.opts.StatsInterval,
		MetricsIntervalSecs: row.MetricsIntervalSecs, SnapshotRequired: ph.snapshot})
	return ph, err
}

func fillFromHello(row *store.Client, c *Conn, now time.Time) {
	hl := c.hello
	row.MAC, row.ClientIP = hl.MAC, hl.ClientIP
	row.MachineID, row.Hostname = hl.MachineID, hl.Hostname
	row.AgentVersion, row.Arch, row.Kernel = hl.AgentVersion, hl.Arch, hl.Kernel
	row.Interfaces = orRaw(hl.Interfaces, "[]")
	row.Capabilities = orRaw(hl.Capabilities, "{}")
	row.Commands = encodeCommands(hl.Commands)
	pp, _ := json.Marshal(nonNil(hl.ProtectedPorts))
	row.ProtectedPorts = pp
	row.RemoteAddr = c.remote
	row.OfflineReason, row.SyncError, row.LastSeenAt = "", "", now
}

func orRaw(b json.RawMessage, def string) json.RawMessage {
	if len(b) == 0 || string(b) == "null" {
		return json.RawMessage(def)
	}
	return b
}

func nonNil(p []int) []int {
	if p == nil {
		return []int{}
	}
	return p
}
