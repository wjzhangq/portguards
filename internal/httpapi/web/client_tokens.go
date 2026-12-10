package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
	"github.com/wjzhangq/portguards/internal/token"
)

func tokenName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return "", badRequest("名称不能为空且不超过 64 个字符")
	}
	return name, nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, badRequest("id 不合法")
	}
	return id, nil
}

func (s *Server) listClientTokens(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	toks, err := s.Store.ListClientTokens(r.Context())
	if err != nil {
		return err
	}
	counts, err := s.Store.CountClientsByToken(r.Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(toks))
	for _, t := range toks {
		out = append(out, map[string]any{"id": t.ID, "name": t.Name, "created_by": t.CreatedBy, "created_at": t.CreatedAt,
			"status": t.Status, "last_used_at": nullTime(t.LastUsedAt), "client_count": counts[t.ID],
			"viewable": t.Viewable})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) createClientToken(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name, err := tokenName(in.Name)
	if err != nil {
		return err
	}
	plain := token.New()
	id, err := s.Store.CreateClientToken(r.Context(), name, token.Hash(plain), plain, rc.User.Itcode)
	if err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "client_token_create",
		Detail: map[string]any{"id": id, "name": name}, OK: true})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name, "token": plain})
	return nil
}

// viewClientToken returns the stored plaintext of a token. Every view is audited.
func (s *Server) viewClientToken(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := s.Store.ClientTokenByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return errf(http.StatusNotFound, "not_found", "Token 不存在")
	}
	if err != nil {
		return err
	}
	if t.Plain == "" {
		return errf(http.StatusNotFound, "not_viewable", "该 Token 创建于旧版本，无法查看，请新建")
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "client_token_view",
		Detail: map[string]any{"id": id, "name": t.Name}, OK: true})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": t.Name, "token": t.Plain})
	return nil
}

func (s *Server) setClientTokenStatus(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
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
	if err := tokenStatusErr(s.Store.SetClientTokenStatus(r.Context(), id, in.Status)); err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "client_token_" + in.Status,
		Detail: map[string]any{"id": id}, OK: true})
	if in.Status != store.TokenEnabled && s.OnClientTokenBlocked != nil {
		s.OnClientTokenBlocked(id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func tokenStatusErr(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return errf(http.StatusNotFound, "not_found", "Token 不存在")
	case errors.Is(err, store.ErrConflict):
		return errf(http.StatusConflict, "conflict", "Token 已吊销，不可恢复")
	}
	return err
}
