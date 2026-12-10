package web

import (
	"errors"
	"net/http"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/store"
)

// setApproval returns a handler for POST /clients/{id}/{approve|reject|revoke}.
func (s *Server) setApproval(action string) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
		c, err := s.loadClient(r)
		if err != nil {
			return err
		}
		state, err := s.Hub.SetApproval(r.Context(), c.ID, rc.User.Itcode, action)
		s.audit(r, rc, c.ID, "client_"+action, map[string]string{"mac": c.MAC, "client_ip": c.ClientIP,
			"hostname": c.Hostname, "machine_id": c.MachineID, "from": c.Approval}, err)
		if errors.Is(err, hub.ErrBadTransition) {
			return errf(http.StatusConflict, "bad_state", "当前审批状态不允许该操作")
		} else if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "approval": state})
		return nil
	}
}

// sshEvents serves GET /clients/{id}/ssh-events.
func (s *Server) sshEvents(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	f := store.SSHFilter{Result: q.Get("result"), User: q.Get("user"), SrcIP: q.Get("src_ip")}
	if f.Result != "" && f.Result != "success" && f.Result != "failure" {
		return badRequest("result 必须是 success 或 failure")
	}
	if f.From, err = queryTime(r, "from"); err != nil {
		return err
	}
	if f.To, err = queryTime(r, "to"); err != nil {
		return err
	}
	if f.Limit, err = queryInt(r, "limit", 50); err != nil {
		return err
	}
	if f.Offset, err = queryInt(r, "offset", 0); err != nil {
		return err
	}
	events, total, err := s.Store.QuerySSHEvents(r.Context(), c.ID, f)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "dropped": c.SSHDropped, "events": events})
	return nil
}
