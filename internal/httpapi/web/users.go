package web

import (
	"errors"
	"net/http"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/store"
)

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	users, err := s.Store.ListUsers(r.Context())
	if err != nil {
		return err
	}
	counts, err := s.Store.CountApplicationsByUser(r.Context())
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, map[string]any{
			"itcode": u.Itcode, "is_admin": u.IsAdmin, "created_at": u.CreatedAt, "last_login_at": nullTime(u.LastLoginAt),
			"last_login_ip": u.LastLoginIP, "application_count": counts[u.Itcode],
			"is_initial_admin": s.Auth.IsInitialAdmin(u.Itcode),
		})
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) addUser(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		Itcode  string `json:"itcode"`
		IsAdmin bool   `json:"is_admin"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if !config.ItcodeRe.MatchString(in.Itcode) {
		return badRequest("itcode 格式不正确")
	}
	err := s.Store.CreateUser(r.Context(), in.Itcode, in.IsAdmin)
	if errors.Is(err, store.ErrConflict) {
		return errf(http.StatusConflict, "conflict", "用户已存在")
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "user_add",
		Detail: map[string]any{"itcode": in.Itcode, "is_admin": in.IsAdmin}, OK: err == nil})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) setAdmin(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	itcode := r.PathValue("itcode")
	var in struct {
		IsAdmin bool `json:"is_admin"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if s.Auth.IsInitialAdmin(itcode) {
		return errf(http.StatusForbidden, "forbidden", "不能修改初始管理员的身份")
	}
	if err := s.Store.SetAdmin(r.Context(), itcode, in.IsAdmin); errors.Is(err, store.ErrNotFound) {
		return errf(http.StatusNotFound, "not_found", "用户不存在")
	} else if err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "role_change",
		Detail: map[string]any{"itcode": itcode, "is_admin": in.IsAdmin}, OK: true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	itcode := r.PathValue("itcode")
	if s.Auth.IsInitialAdmin(itcode) {
		return errf(http.StatusForbidden, "forbidden", "不能删除初始管理员")
	}
	if err := s.Store.DeleteUser(r.Context(), itcode); errors.Is(err, store.ErrNotFound) {
		return errf(http.StatusNotFound, "not_found", "用户不存在")
	} else if err != nil {
		return err
	}
	s.Auth.Sessions.DeleteUser(itcode)
	if err := s.Store.DeleteAddressesByUser(r.Context(), itcode); err != nil {
		return err
	}
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, Action: "user_delete",
		Detail: map[string]any{"itcode": itcode}, OK: true})
	if s.OnUserDeleted != nil {
		s.OnUserDeleted(itcode)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}
