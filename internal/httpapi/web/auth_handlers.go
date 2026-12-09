package web

import (
	"errors"
	"net/http"

	"github.com/wjzhangq/portguards/internal/auth"
)

func (s *Server) loginCode(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		Itcode string `json:"itcode"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	err := s.Auth.RequestCode(r.Context(), in.Itcode, rc.IP)
	var tooSoon *auth.TooSoonError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return nil
	case errors.Is(err, auth.ErrBadItcode):
		return badRequest("itcode 格式不正确")
	case errors.As(err, &tooSoon):
		return errf(http.StatusTooManyRequests, "too_soon", "验证码已发送，请 "+itoa(int(tooSoon.Wait.Seconds())+1)+" 秒后再试")
	case errors.Is(err, auth.ErrRateLimited):
		return errf(http.StatusTooManyRequests, "rate_limited", "请求过于频繁，请稍后再试")
	case errors.Is(err, auth.ErrSendFailed):
		return errf(http.StatusBadGateway, "send_failed", "验证码发送失败")
	}
	return err
}

func (s *Server) loginVerify(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		Itcode string `json:"itcode"`
		Code   string `json:"code"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	sess, err := s.Auth.Login(r.Context(), in.Itcode, in.Code, rc.IP)
	switch {
	case errors.Is(err, auth.ErrBadItcode):
		return badRequest("itcode 格式不正确")
	case errors.Is(err, auth.ErrCodeInvalid):
		return badRequest("验证码错误或已过期")
	case err != nil:
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: sess.ID, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.RealIP.IsHTTPS(r), MaxAge: int(s.Cfg.Auth.SessionTTL.D().Seconds()),
	})
	u, err := s.Store.GetUser(r.Context(), sess.Itcode)
	if err != nil {
		return err
	}
	return s.me(w, r, &reqCtx{IP: rc.IP, Session: &sess, User: u})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	s.Auth.Sessions.Delete(rc.Session.ID)
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.RealIP.IsHTTPS(r)})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	writeJSON(w, http.StatusOK, map[string]any{
		"itcode": rc.User.Itcode, "is_admin": rc.User.IsAdmin, "csrf_token": rc.Session.CSRF, "ip": rc.IP,
	})
	return nil
}
