package web

import (
	"net/http"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
	"github.com/wjzhangq/portguards/internal/token"
)

func (s *Server) listAPITokens(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	toks, err := s.Store.ListAPITokens(r.Context())
	if err != nil {
		return err
	}
	now := time.Now()
	out := make([]map[string]any, 0, len(toks))
	for _, t := range toks {
		status := t.Status
		if status == store.TokenEnabled && !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt) {
			status = "expired"
		}
		out = append(out, map[string]any{"id": t.ID, "name": t.Name, "itcode": t.Itcode, "status": status,
			"expires_at": nullTime(t.ExpiresAt), "created_at": t.CreatedAt, "last_used_at": nullTime(t.LastUsedAt)})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) createAPIToken(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		Name      string     `json:"name"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name, err := tokenName(in.Name)
	if err != nil {
		return err
	}
	var exp time.Time
	if in.ExpiresAt != nil {
		if !in.ExpiresAt.After(time.Now()) {
			return badRequest("过期时间必须晚于当前时间")
		}
		exp = *in.ExpiresAt
	}
	plain := token.New()
	id, err := s.Store.CreateAPIToken(r.Context(), name, token.Hash(plain), rc.User.Itcode, exp)
	if err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "api_token_create",
		Detail: map[string]any{"id": id, "name": name, "expires_at": nullTime(exp)}, OK: true})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "token": plain})
	return nil
}

func (s *Server) revokeAPIToken(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := tokenStatusErr(s.Store.SetAPITokenStatus(r.Context(), id, store.TokenRevoked)); err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "api_token_revoke",
		Detail: map[string]any{"id": id}, OK: true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) setAPITokenStatus(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Status string `json:"status"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Status != store.TokenEnabled && in.Status != store.TokenDisabled && in.Status != store.TokenRevoked {
		return badRequest("status 必须是 enabled / disabled / revoked")
	}
	if err := tokenStatusErr(s.Store.SetAPITokenStatus(r.Context(), id, in.Status)); err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "api_token_" + in.Status,
		Detail: map[string]any{"id": id}, OK: true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}
