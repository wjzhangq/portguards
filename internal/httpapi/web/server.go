// Package web serves /api/web/*, the JSON API used by the browser UI.
// It authenticates with the session cookie and checks a CSRF token on writes.
package web

import (
	"net/http"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/auth"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/realip"
	"github.com/wjzhangq/portguards/internal/selfservice"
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
	Hub    *hub.Hub

	// Self serves the self-service pages; required.
	Self *selfservice.Service
	// OnUserDeleted revokes the user's self-service applications.
	OnUserDeleted func(itcode string)
	// OnClientTokenBlocked closes live connections using the token (4004).
	OnClientTokenBlocked func(tokenID int64)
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

	s.route("GET /api/web/self/home", user, s.selfHome)
	s.route("GET /api/web/self/servers", user, s.selfServers)
	s.route("GET /api/web/self/servers/{id}/ports", user, s.selfPorts)
	s.route("POST /api/web/self/applications", user, s.selfApply)
	s.route("DELETE /api/web/self/applications/{id}", user, s.selfRevoke)
	s.route("GET /api/web/self/addresses", user, s.selfAddresses)
	s.route("POST /api/web/self/addresses", user, s.selfAddAddress)
	s.route("PUT /api/web/self/addresses/{id}", user, s.selfUpdateAddress)
	s.route("DELETE /api/web/self/addresses/{id}", user, s.selfDeleteAddress)

	s.route("GET /api/web/users", admin, s.listUsers)
	s.route("POST /api/web/users", admin, s.addUser)
	s.route("PUT /api/web/users/{itcode}/admin", admin, s.setAdmin)
	s.route("DELETE /api/web/users/{itcode}", admin, s.deleteUser)

	s.route("GET /api/web/clients", admin, s.listClients)
	s.route("GET /api/web/clients/{id}", admin, s.getClient)
	s.route("PATCH /api/web/clients/{id}", admin, s.patchClient)
	s.route("DELETE /api/web/clients/{id}", admin, s.deleteClient)
	s.route("GET /api/web/clients/{id}/ports", admin, s.listPorts)
	s.route("GET /api/web/clients/{id}/ports/{port}", admin, s.getPort)
	s.route("POST /api/web/clients/{id}/cmd", admin, s.clientCmd)
	s.route("PUT /api/web/clients/{id}/policy", admin, s.putPolicy)
	s.route("GET /api/web/clients/{id}/stats", admin, s.clientStats)
	s.route("GET /api/web/clients/{id}/samples", admin, s.clientSamples)
	s.route("GET /api/web/audit", admin, s.listAudit)

	s.route("GET /api/web/client-tokens", admin, s.listClientTokens)
	s.route("POST /api/web/client-tokens", admin, s.createClientToken)
	s.route("POST /api/web/client-tokens/{id}/status", admin, s.setClientTokenStatus)
	s.route("GET /api/web/client-tokens/{id}/token", admin, s.viewClientToken)
	s.route("GET /api/web/api-tokens", admin, s.listAPITokens)
	s.route("POST /api/web/api-tokens", admin, s.createAPIToken)
	s.route("POST /api/web/api-tokens/{id}/revoke", admin, s.revokeAPIToken)
	s.route("POST /api/web/api-tokens/{id}/status", admin, s.setAPITokenStatus)
	s.mux.Handle("/api/web/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "接口不存在")
	}))
}
