package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestLoginFlow(t *testing.T) {
	e := newEnv(t)
	anon := e.anon()
	if code, _ := anon.do("GET", "/api/web/me", nil, nil); code != 401 {
		t.Fatalf("anon me: %d", code)
	}
	c := e.login("zhangsan")
	var me struct {
		Itcode  string `json:"itcode"`
		IsAdmin bool   `json:"is_admin"`
		IP      string `json:"ip"`
		CSRF    string `json:"csrf_token"`
	}
	if code, _ := c.do("GET", "/api/web/me", nil, &me); code != 200 || me.Itcode != "zhangsan" || me.IsAdmin || me.IP != "127.0.0.1" || me.CSRF == "" {
		t.Fatalf("me: %d %+v", code, me)
	}
	u, err := e.deps.Store.GetUser(t.Context(), "zhangsan")
	if err != nil || u.LastLoginIP != "127.0.0.1" || u.LastLoginAt.IsZero() {
		t.Fatalf("user not recorded: %+v %v", u, err)
	}
	admin := e.login("admin")
	admin.do("GET", "/api/web/me", nil, &me)
	if !me.IsAdmin {
		t.Fatal("initial admin")
	}
	// logout without CSRF header is rejected
	noCSRF := *c
	noCSRF.csrf = ""
	if code, _ := noCSRF.do("POST", "/api/web/logout", map[string]any{}, nil); code != http.StatusForbidden {
		t.Fatalf("csrf: %d", code)
	}
	if code, _ := c.do("POST", "/api/web/logout", map[string]any{}, nil); code != 200 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := c.do("GET", "/api/web/me", nil, nil); code != 401 {
		t.Fatalf("after logout: %d", code)
	}
}

func TestLoginErrors(t *testing.T) {
	e := newEnv(t)
	c := e.anon()
	if code, _ := c.do("POST", "/api/web/login/code", map[string]string{"itcode": "bad itcode"}, nil); code != 400 {
		t.Fatalf("bad itcode: %d", code)
	}
	c.do("POST", "/api/web/login/code", map[string]string{"itcode": "lisi"}, nil)
	code, body := c.do("POST", "/api/web/login/verify", map[string]string{"itcode": "lisi", "code": "x"}, nil)
	if code != 400 || !strings.Contains(body, "验证码") {
		t.Fatalf("wrong code: %d %s", code, body)
	}
	e2 := newEnvWithMail(t, "http://127.0.0.1:1/unreachable")
	code, body = e2.anon().do("POST", "/api/web/login/code", map[string]string{"itcode": "lisi"}, nil)
	if code != 502 || !strings.Contains(body, "验证码发送失败") {
		t.Fatalf("send failure: %d %s", code, body)
	}
}

func TestRequiresJSON(t *testing.T) {
	e := newEnv(t)
	resp, err := http.Post(e.srv.URL+"/api/web/login/code", "application/x-www-form-urlencoded", strings.NewReader("itcode=a"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("form post: %d", resp.StatusCode)
	}
}
