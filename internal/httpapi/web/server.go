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
	// GitHubAPI overrides the release API origin. Empty uses https://api.github.com.
	GitHubAPI string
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

	s.route("GET /api/web/metrics", admin, s.listMetrics)
	s.route("GET /api/web/clients", admin, s.listClients)
	s.route("GET /api/web/clients/{id}", admin, s.getClient)
	s.route("GET /api/web/clients/{id}/metrics", admin, s.getMetrics)
	s.route("PUT /api/web/clients/{id}/metrics/interval", admin, s.setMetricsInterval)
	s.route("POST /api/web/clients/{id}/metrics/query", admin, s.queryMetrics)
	s.route("PATCH /api/web/clients/{id}", admin, s.patchClient)
	s.route("DELETE /api/web/clients/{id}", admin, s.deleteClient)
	s.tagRoutes()
	s.route("GET /api/web/clients/{id}/ports", admin, s.listPorts)
	s.route("GET /api/web/clients/{id}/ports/{port}", admin, s.getPort)
	s.route("DELETE /api/web/clients/{id}/ports/{port}", admin, s.deletePort)
	s.route("POST /api/web/clients/{id}/cmd", admin, s.clientCmd)
	s.route("POST /api/web/clients/{id}/upgrade", admin, s.upgradeClient)
	s.route("GET /api/web/packages", admin, s.listPackages)
	s.route("POST /api/web/packages", admin, s.uploadPackage)
	s.route("POST /api/web/packages/github", admin, s.importGitHubRelease)
	s.route("DELETE /api/web/packages/{id}", admin, s.deletePackage)
	s.route("POST /api/web/packages/{id}/download-link", admin, s.createPackageDownloadLink)
	s.route("GET /download/package/{token}", public, s.downloadPackage)
	s.route("POST /api/web/upgrades/batch", admin, s.batchUpgrade)
	s.route("GET /api/web/upgrades", admin, s.listUpgrades)
	s.route("POST /api/web/upgrades/{id}/cancel", admin, s.cancelUpgrade)
	s.route("PUT /api/web/clients/{id}/policy", admin, s.putPolicy)
	s.route("GET /api/web/clients/{id}/stats", admin, s.clientStats)
	s.route("GET /api/web/clients/{id}/samples", admin, s.clientSamples)
	s.route("POST /api/web/clients/{id}/approve", admin, s.setApproval(hub.ActionApprove))
	s.route("POST /api/web/clients/{id}/reject", admin, s.setApproval(hub.ActionReject))
	s.route("POST /api/web/clients/{id}/revoke", admin, s.setApproval(hub.ActionRevoke))
	s.route("GET /api/web/clients/{id}/ssh-events", admin, s.sshEvents)
	s.route("GET /api/web/clients/{id}/access-events", admin, s.accessEvents)
	s.route("GET /api/web/clients/{id}/sample-events", admin, s.sampleEvents)
	s.route("GET /api/web/clients/{id}/egress-events", admin, s.egressEvents)
	s.route("GET /api/web/egress-events", admin, s.listEgress)
	s.route("GET /api/web/audit", admin, s.listAudit)
	s.route("POST /api/web/proc-find", admin, s.procFind)

	s.route("GET /api/web/api-tokens", admin, s.listAPITokens)
	s.route("POST /api/web/api-tokens", admin, s.createAPIToken)
	s.route("POST /api/web/api-tokens/{id}/revoke", admin, s.revokeAPIToken)
	s.route("POST /api/web/api-tokens/{id}/status", admin, s.setAPITokenStatus)
	s.route("GET /download/upgrade/{token}", public, s.downloadUpgrade)
	s.mux.Handle("/api/web/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "接口不存在")
	}))
}

func (s *Server) tagRoutes() {
	s.route("PUT /api/web/clients/{id}/tags", admin, s.putClientTags)
	s.route("GET /api/web/tag-groups", admin, s.listTagGroups)
	s.route("POST /api/web/tag-groups", admin, s.createTagGroup)
	s.route("PATCH /api/web/tag-groups/{id}", admin, s.patchTagGroup)
	s.route("DELETE /api/web/tag-groups/{id}", admin, s.deleteTagGroup)
	s.route("POST /api/web/tag-groups/{id}/values", admin, s.createTagValue)
	s.route("PATCH /api/web/tag-values/{id}", admin, s.patchTagValue)
	s.route("DELETE /api/web/tag-values/{id}", admin, s.deleteTagValue)
}
