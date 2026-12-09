// Package web serves /api/web/*, the JSON API used by the browser UI.
// It authenticates with the session cookie and checks a CSRF token on writes.
package web

import (
	"net/http"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/auth"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/realip"
	"github.com/wjzhangq/portguards/internal/store"
)

const sessionCookie = "pg_session"

// Deps are the services the web API needs.
type Deps struct {
	Cfg    *config.Config
	Store  *store.Store
	Audit  *audit.Logger
	Auth   *auth.Service
	RealIP *realip.Resolver
}

type Server struct {
	*Deps
	mux *http.ServeMux
}

func New(d *Deps) *Server {
	s := &Server{Deps: d, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler { return s.mux }

// route registers h with the given access level.
func (s *Server) route(pattern string, level access, h handlerFunc) {
	s.mux.Handle(pattern, s.wrap(level, h))
}

func (s *Server) routes() {
	s.route("POST /api/web/login/code", public, s.loginCode)
	s.route("POST /api/web/login/verify", public, s.loginVerify)
	s.route("POST /api/web/logout", user, s.logout)
	s.route("GET /api/web/me", user, s.me)
	s.mux.Handle("/api/web/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "接口不存在")
	}))
}
