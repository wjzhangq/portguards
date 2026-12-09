package web

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/store"
	"github.com/wjzhangq/portguards/internal/token"
)

// APIHandler serves the read-only REST API under /api/v1 (PRD §9). It
// reuses the admin handlers of the web API, authenticated by API token.
func (s *Server) APIHandler() http.Handler {
	mux := http.NewServeMux()
	route := func(pattern string, h handlerFunc) { mux.Handle("GET "+pattern, s.wrapAPI(h)) }
	route("/api/v1/clients", s.listClients)
	route("/api/v1/clients/{id}", s.getClient)
	route("/api/v1/clients/{id}/ports", s.listPorts)
	route("/api/v1/clients/{id}/ports/{port}", s.getPort)
	route("/api/v1/clients/{id}/stats", s.clientStats)
	route("/api/v1/clients/{id}/samples", s.clientSamples)
	mux.Handle("/api/v1/", s.wrapAPI(func(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
		return errf(http.StatusNotFound, "not_found", "接口不存在")
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !safeMethod(r.Method) {
			w.Header().Set("Allow", "GET, HEAD")
			writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "REST API 只允许 GET")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) wrapAPI(h handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		rc := &reqCtx{IP: s.RealIP.ClientIP(r)}
		t, err := s.apiAuth(r, rc)
		if err == nil {
			err = h(sw, r, rc)
		}
		if err != nil {
			ae := asAPIError(err)
			if ae == nil {
				slog.Error("api handler failed", "path", r.URL.Path, "err", err)
				ae = &apiError{http.StatusInternalServerError, "internal", "服务器内部错误"}
			}
			if ae.Status == http.StatusUnauthorized {
				sw.Header().Set("WWW-Authenticate", `Bearer realm="portguard"`)
			}
			writeErr(sw, ae.Status, ae.Code, ae.Message)
		}
		if t == nil {
			return // unauthenticated calls have no identity to audit
		}
		path := r.URL.Path
		if r.URL.RawQuery != "" {
			path += "?" + r.URL.RawQuery
		}
		s.Audit.Log(r.Context(), audit.Entry{Actor: t.Itcode, ClientID: r.PathValue("id"), Action: "api_call",
			OK: sw.status < 400, Detail: map[string]any{"token_id": t.ID, "token_name": t.Name, "method": r.Method,
				"path": path, "status": sw.status, "ip": rc.IP}})
	})
}

// apiAuth resolves the bearer token. The returned token is non-nil whenever
// it was valid, even if its user is not allowed, so the call is audited.
func (s *Server) apiAuth(r *http.Request, rc *reqCtx) (*store.APIToken, error) {
	unauth := errf(http.StatusUnauthorized, "unauthenticated", "缺少或无效的 API Token")
	raw, ok := token.Bearer(r.Header.Get("Authorization"))
	if !ok {
		return nil, unauth
	}
	t, err := s.Store.APITokenByHash(r.Context(), token.Hash(raw))
	if errors.Is(err, store.ErrNotFound) {
		return nil, unauth
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if t.Status != store.TokenEnabled || (!t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt)) {
		return nil, errf(http.StatusUnauthorized, "unauthenticated", "API Token 已失效")
	}
	if err := s.Store.TouchAPIToken(r.Context(), t.ID, now); err != nil {
		slog.Warn("touch api token failed", "token_id", t.ID, "err", err)
	}
	u, err := s.Store.GetUser(r.Context(), t.Itcode)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !u.IsAdmin) {
		return t, errf(http.StatusForbidden, "forbidden", "Token 绑定的用户不再是管理员")
	}
	if err != nil {
		return t, err
	}
	rc.User = u
	return t, nil
}
