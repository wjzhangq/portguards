package hub

import (
	"context"
	"errors"

	"github.com/wjzhangq/portguards/internal/store"
)

// ErrBadTransition means the approval change is not allowed from the
// client's current state.
var ErrBadTransition = errors.New("approval change not allowed in current state")

// Approval actions accepted by SetApproval.
const (
	ActionApprove = "approve"
	ActionReject  = "reject"
	ActionRevoke  = "revoke"
)

// SetApproval applies an admin decision (protocol.md 3):
//   - approve: pending/rejected -> approved; a waiting connection gets welcome
//   - reject:  pending/approved -> rejected; a live connection is closed with 4011
//   - revoke:  approved -> pending; a live connection is closed with 4004
//
// It returns the client's new approval state.
func (h *Hub) SetApproval(ctx context.Context, clientID, operator, action string) (string, error) {
	unlock, err := h.lock(ctx, clientID)
	if err != nil {
		return "", err
	}
	defer unlock()
	row, err := h.st.ClientByID(ctx, clientID)
	if err != nil {
		return "", err
	}
	next, ok := transition(row.Approval, action)
	if !ok {
		return row.Approval, ErrBadTransition
	}
	f := store.Fields{"approval": next, "approved_by": "", "approved_at": nil}
	if next == store.ApprovalApproved {
		f["approved_by"], f["approved_at"] = operator, h.now()
	}
	if err := h.st.UpdateClientFields(ctx, clientID, f); err != nil {
		return "", err
	}
	c := h.anyConn(clientID)
	if c == nil {
		return next, nil
	}
	switch {
	case !c.admitted.Load():
		// still waiting in awaitApproval; it acts on the decision itself
		select {
		case c.decision <- next:
		default:
		}
	case next == store.ApprovalRejected:
		c.SetOfflineReason("rejected")
		c.send("error", "", map[string]any{"error": ErrorObj{Code: "rejected",
			Message: "client was rejected by an administrator"}})
		c.closeWith(CloseRejected, "rejected")
	case next == store.ApprovalPending:
		c.SetOfflineReason("approval revoked")
		c.closeWith(CloseRevoked, "approval revoked")
	}
	return next, nil
}

func transition(cur, action string) (string, bool) {
	switch action {
	case ActionApprove:
		return store.ApprovalApproved, cur == store.ApprovalPending || cur == store.ApprovalRejected
	case ActionReject:
		return store.ApprovalRejected, cur == store.ApprovalPending || cur == store.ApprovalApproved
	case ActionRevoke:
		return store.ApprovalPending, cur == store.ApprovalApproved
	}
	return "", false
}
