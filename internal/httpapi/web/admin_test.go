package web

import (
	"testing"

	"github.com/wjzhangq/portguards/internal/token"
)

func TestUserManagement(t *testing.T) {
	e := newEnv(t)
	var deleted []string
	e.deps.OnUserDeleted = func(itcode string) { deleted = append(deleted, itcode) }
	adm := e.login("admin")
	normal := e.login("bob")
	if code, _ := normal.do("GET", "/api/web/users", nil, nil); code != 403 {
		t.Fatalf("non-admin list users: %d", code)
	}
	if code, _ := adm.do("POST", "/api/web/users", map[string]any{"itcode": "carol", "is_admin": true}, nil); code != 200 {
		t.Fatalf("add: %d", code)
	}
	if code, _ := adm.do("POST", "/api/web/users", map[string]any{"itcode": "carol"}, nil); code != 409 {
		t.Fatalf("dup add: %d", code)
	}
	if code, _ := adm.do("POST", "/api/web/users", map[string]any{"itcode": "a b"}, nil); code != 400 {
		t.Fatalf("bad itcode: %d", code)
	}
	var list []map[string]any
	adm.do("GET", "/api/web/users", nil, &list)
	if len(list) != 3 {
		t.Fatalf("list: %v", list)
	}
	// promote bob; takes effect immediately for his existing session
	adm.do("PUT", "/api/web/users/bob/admin", map[string]any{"is_admin": true}, nil)
	if code, _ := normal.do("GET", "/api/web/users", nil, nil); code != 200 {
		t.Fatalf("promoted bob: %d", code)
	}
	// initial admin is protected
	if code, _ := normal.do("PUT", "/api/web/users/admin/admin", map[string]any{"is_admin": false}, nil); code != 403 {
		t.Fatalf("demote initial admin: %d", code)
	}
	if code, _ := normal.do("DELETE", "/api/web/users/admin", nil, nil); code != 403 {
		t.Fatalf("delete initial admin: %d", code)
	}
	if code, _ := adm.do("DELETE", "/api/web/users/bob", nil, nil); code != 200 {
		t.Fatalf("delete bob: %d", code)
	}
	if code, _ := normal.do("GET", "/api/web/me", nil, nil); code != 401 {
		t.Fatalf("deleted user's session must end: %d", code)
	}
	if len(deleted) != 1 || deleted[0] != "bob" {
		t.Fatalf("hook: %v", deleted)
	}
}

func TestAPITokens(t *testing.T) {
	e := newEnv(t)
	adm := e.login("admin")
	var created struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	code, body := adm.do("POST", "/api/web/api-tokens", map[string]any{"name": "ext", "expires_at": "2030-01-01T00:00:00Z"}, &created)
	if code != 200 || created.Token == "" {
		t.Fatalf("%d %s", code, body)
	}
	tok, _ := e.deps.Store.APITokenByHash(t.Context(), token.Hash(created.Token))
	if tok.Itcode != "admin" || tok.ExpiresAt.Year() != 2030 {
		t.Fatalf("%+v", tok)
	}
	if code, _ := adm.do("POST", "/api/web/api-tokens", map[string]any{"name": "old", "expires_at": "2001-01-01T00:00:00Z"}, nil); code != 400 {
		t.Fatalf("past expiry: %d", code)
	}
	status := "/api/web/api-tokens/" + itoa(int(created.ID)) + "/status"
	if code, _ := adm.do("POST", status, map[string]any{"status": "disabled"}, nil); code != 200 {
		t.Fatalf("disable: %d", code)
	}
	if tok, _ := e.deps.Store.APITokenByHash(t.Context(), token.Hash(created.Token)); tok.Status != "disabled" {
		t.Fatalf("after disable: %+v", tok)
	}
	if code, _ := adm.do("POST", status, map[string]any{"status": "enabled"}, nil); code != 200 {
		t.Fatalf("enable: %d", code)
	}
	if code, _ := adm.do("POST", status, map[string]any{"status": "bogus"}, nil); code != 400 {
		t.Fatalf("bad status: %d", code)
	}
	if code, _ := adm.do("POST", "/api/web/api-tokens/99999/status", map[string]any{"status": "disabled"}, nil); code != 404 {
		t.Fatalf("missing token: %d", code)
	}
	if code, _ := adm.do("POST", "/api/web/api-tokens/"+itoa(int(created.ID))+"/revoke", map[string]any{}, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	var list []map[string]any
	adm.do("GET", "/api/web/api-tokens", nil, &list)
	if len(list) != 1 || list[0]["status"] != "revoked" {
		t.Fatalf("%v", list)
	}
	if code, _ := adm.do("POST", status, map[string]any{"status": "enabled"}, nil); code != 409 {
		t.Fatalf("re-enable revoked: %d", code)
	}
}
