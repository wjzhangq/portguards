package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/auth"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/realip"
	"github.com/wjzhangq/portguards/internal/reports"
	"github.com/wjzhangq/portguards/internal/selfservice"
	"github.com/wjzhangq/portguards/internal/store"
)

type env struct {
	t     *testing.T
	srv   *httptest.Server
	deps  *Deps
	mu    sync.Mutex
	codes map[string]string // email -> last code
}

var codeRe = regexp.MustCompile(`<b>(\d+)</b>`)

func newEnv(t *testing.T) *env { return newEnvWithMail(t, "") }

func newEnvWithMail(t *testing.T, mailURL string) *env {
	e := &env{t: t, codes: map[string]string{}}
	mail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]string
		json.NewDecoder(r.Body).Decode(&m)
		e.mu.Lock()
		e.codes[m["email"]] = codeRe.FindStringSubmatch(m["html"])[1]
		e.mu.Unlock()
	}))
	t.Cleanup(mail.Close)
	dbPath := filepath.Join(t.TempDir(), "w.db")
	cfg := config.Default()
	cfg.Database = dbPath
	cfg.Auth.EmailDomain, cfg.Auth.SendCodeURL = "example.com", mail.URL
	if mailURL != "" {
		cfg.Auth.SendCodeURL = mailURL
	}
	cfg.Auth.CodeResendInterval = 0
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	al := audit.New(st)
	rip, _ := realip.New([]string{"127.0.0.1"})
	hopts := hub.DefaultOptions(60)
	hopts.ReplyTimeout = 2 * time.Second
	h := hub.New(st, al, hopts)
	t.Cleanup(h.Shutdown)
	self := selfservice.New(cfg.SelfService, st, h, al)
	h.OnPolicyChanged = self.OnPolicyChanged
	h.OnReport = reports.New(st, al).Hook
	e.deps = &Deps{Cfg: &cfg, Store: st, Audit: al, Auth: auth.NewService(cfg.Auth, st, al), RealIP: rip, Hub: h,
		Self: self, OnUserDeleted: self.RevokeUser}
	e.deps.Auth.EnsureInitialAdmin(t.Context())
	mux := http.NewServeMux()
	mux.Handle("/ws", h)
	ws := New(e.deps)
	mux.Handle("/api/web/", ws.Handler())
	mux.Handle("/api/v1/", ws.APIHandler())
	mux.Handle("/download/", ws.Handler())
	e.srv = httptest.NewServer(mux)
	t.Cleanup(e.srv.Close)
	return e
}

// client is a browser-like client with a cookie jar and CSRF token.
type client struct {
	e    *env
	hc   *http.Client
	csrf string
	xff  string // X-Forwarded-For sent with every request (the test server is a trusted proxy)
}

func (e *env) anon() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, hc: &http.Client{Jar: jar}}
}

// login performs the full code login flow for itcode.
func (e *env) login(itcode string) *client {
	c := e.anon()
	if code, _ := c.do("POST", "/api/web/login/code", map[string]string{"itcode": itcode}, nil); code != 200 {
		e.t.Fatalf("login/code: %d", code)
	}
	e.mu.Lock()
	vc := e.codes[itcode+"@example.com"]
	e.mu.Unlock()
	var me struct {
		CSRF string `json:"csrf_token"`
	}
	if code, body := c.do("POST", "/api/web/login/verify", map[string]string{"itcode": itcode, "code": vc}, &me); code != 200 {
		e.t.Fatalf("login/verify: %d %s", code, body)
	}
	c.csrf = me.CSRF
	return c
}

// do sends a JSON request and decodes the response into out (if non-nil).
func (c *client) do(method, path string, in, out any) (int, string) {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, body)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	if c.xff != "" {
		req.Header.Set("X-Forwarded-For", c.xff)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		json.Unmarshal(raw, out)
	}
	return resp.StatusCode, string(raw)
}
