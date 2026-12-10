package hub

import (
	"context"
	"encoding/json"
	"errors"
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

// attach loads or creates the client row, sends welcome and returns the
// initial phase.
func (h *Hub) attach(c *Conn) (*phase, error) {
	ctx := context.Background()
	hl := c.hello
	now := h.now()
	row, err := h.st.ClientByIP(ctx, hl.ClientIP)
	if errors.Is(err, store.ErrNotFound) {
		row = &store.Client{ClientIP: hl.ClientIP, Policy: []byte(`{"default_mode":"allow","ports":[]}`),
			Revision: hl.Revision, AppliedRevision: hl.Revision, AckedSeq: hl.LastSeq}
		fillFromHello(row, c, now)
		if err := h.st.CreateClient(ctx, row); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	unlock, err := h.lock(c.ctx, row.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if row, err = h.st.ClientByID(ctx, row.ID); err != nil {
		return nil, err
	}
	if row.MachineID != "" && row.MachineID != hl.MachineID {
		h.audit.Log(ctx, audit.Entry{Actor: audit.ClientActor(hl.ClientIP), ClientID: row.ID, Action: "machine_changed",
			Detail: map[string]string{"old": row.MachineID, "new": hl.MachineID}, OK: true})
	}
	fillFromHello(row, c, now)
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
	row.AppliedRevision = hl.Revision
	if err := h.st.UpdateClient(ctx, row); err != nil {
		return nil, err
	}
	c.clientID = row.ID
	h.mu.Lock()
	if h.byIP[hl.ClientIP] == c {
		h.byID[row.ID] = c
	}
	h.mu.Unlock()
	_, err = c.send("welcome", c.helloID, Welcome{Protocol: ProtocolVersion, ClientID: row.ID, AckedSeq: row.AckedSeq,
		StatsIntervalSecs: h.opts.StatsInterval, SnapshotRequired: ph.snapshot})
	return ph, err
}

func fillFromHello(row *store.Client, c *Conn, now time.Time) {
	hl := c.hello
	row.MachineID, row.Hostname, row.AgentVersion, row.Kernel = hl.MachineID, hl.Hostname, hl.AgentVersion, hl.Kernel
	row.Interfaces = orRaw(hl.Interfaces, "[]")
	row.Capabilities = orRaw(hl.Capabilities, "{}")
	pp, _ := json.Marshal(nonNil(hl.ProtectedPorts))
	row.ProtectedPorts = pp
	row.TokenID, row.RemoteAddr = c.tokenID, c.remote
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
