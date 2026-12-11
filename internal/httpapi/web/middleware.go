package web

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/wjzhangq/portguards/internal/auth"
	"github.com/wjzhangq/portguards/internal/store"
)

type access int

const (
	public access = iota
	user
	admin
)

// reqCtx is the per-request identity passed to handlers.
type reqCtx struct {
	IP      string
	Session *auth.Session
	User    *store.User
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, rc *reqCtx) error

func safeMethod(m string) bool { return m == http.MethodGet || m == http.MethodHead }

func allowedBody(r *http.Request) bool {
	if r.ContentLength == 0 {
		return true
	}
	if isJSON(r) {
		return true
	}
	// Allow multipart/form-data for POST /api/web/packages
	if r.Method == http.MethodPost && r.URL.Path == "/api/web/packages" {
		return true
	}
	return false
}

func (s *Server) wrap(level access, h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := s.serve(w, r, level, h); err != nil {
			if ae := asAPIError(err); ae != nil {
				writeErr(w, ae.Status, ae.Code, ae.Message)
				return
			}
			slog.Error("web handler failed", "method", r.Method, "path", r.URL.Path, "err", err)
			writeErr(w, http.StatusInternalServerError, "internal", "服务器内部错误")
		}
	})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, level access, h handlerFunc) error {
	rc := &reqCtx{IP: s.RealIP.ClientIP(r)}
	if !safeMethod(r.Method) && r.ContentLength != 0 && !allowedBody(r) {
		return errf(http.StatusUnsupportedMediaType, "invalid_argument", "请求必须是 JSON")
	}
	if level == public {
		return h(w, r, rc)
	}
	ck, err := r.Cookie(sessionCookie)
	if err != nil {
		return errf(http.StatusUnauthorized, "unauthenticated", "请先登录")
	}
	sess := s.Auth.Sessions.Get(ck.Value, time.Now())
	if sess == nil {
		return errf(http.StatusUnauthorized, "unauthenticated", "登录已过期，请重新登录")
	}
	if !safeMethod(r.Method) && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(sess.CSRF)) != 1 {
		return errf(http.StatusForbidden, "csrf", "CSRF 校验失败，请刷新页面")
	}
	// is_admin is read from the database on every request so role changes apply immediately.
	u, err := s.Store.GetUser(r.Context(), sess.Itcode)
	if errors.Is(err, store.ErrNotFound) {
		s.Auth.Sessions.Delete(sess.ID)
		return errf(http.StatusUnauthorized, "unauthenticated", "用户不存在")
	}
	if err != nil {
		return err
	}
	if level == admin && !u.IsAdmin {
		return errf(http.StatusForbidden, "forbidden", "需要管理员权限")
	}
	rc.Session, rc.User = sess, u
	return h(w, r, rc)
}
