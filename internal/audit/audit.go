// Package audit records administrative, client and self-service actions.
package audit

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

const System = "system"

// ClientActor is the actor name for operations reported by a client.
func ClientActor(clientIP string) string { return "client:" + clientIP }

type Entry struct {
	Actor    string
	ClientID string
	Action   string
	Detail   any
	OK       bool
}

type Logger struct {
	st  *store.Store
	now func() time.Time
}

func New(st *store.Store) *Logger { return &Logger{st: st, now: time.Now} }

// Log writes an entry. Failures are logged, never returned: auditing must
// not block the operation that was already performed.
func (l *Logger) Log(ctx context.Context, e Entry) {
	var detail []byte
	if e.Detail != nil {
		var err error
		if detail, err = json.Marshal(e.Detail); err != nil {
			detail = nil
		}
	}
	a := &store.AuditLog{TS: l.now(), Actor: e.Actor, ClientID: e.ClientID, Action: e.Action, Detail: detail, OK: e.OK}
	if err := l.st.InsertAudit(context.WithoutCancel(ctx), a); err != nil {
		slog.Error("audit write failed", "action", e.Action, "err", err)
	}
}

func (l *Logger) Query(ctx context.Context, f store.AuditFilter) ([]store.AuditLog, int, error) {
	return l.st.QueryAudit(ctx, f)
}
