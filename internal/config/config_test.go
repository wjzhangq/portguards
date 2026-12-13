package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const minimal = `
auth:
  email_domain: example.com
  send_code_url: https://mail.example.com/api/send
`

func TestDefaults(t *testing.T) {
	c, err := Load(writeFile(t, minimal))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8080" || c.Database != "./data/portguard.db" || c.LogLevel != "info" {
		t.Errorf("top-level defaults wrong: %+v", c)
	}
	if len(c.TrustedProxies) != 1 || c.TrustedProxies[0] != "127.0.0.1" {
		t.Errorf("trusted_proxies default: %v", c.TrustedProxies)
	}
	a := c.Auth
	if a.AdminItcode != "admin" || a.CodeLength != 6 || a.CodeTTL.D() != 5*time.Minute ||
		a.CodeResendInterval.D() != 60*time.Second || a.CodeMaxAttempts != 5 || a.SessionTTL.D() != 168*time.Hour {
		t.Errorf("auth defaults wrong: %+v", a)
	}
	s := c.SelfService
	if s.RenewPeriod.D() != 8760*time.Hour || s.ExpireCheckInterval.D() != time.Hour ||
		s.MacLookupInterval.D() != 5*time.Minute || s.MacLookupMaxAge.D() != 168*time.Hour {
		t.Errorf("self_service defaults wrong: %+v", s)
	}
	if c.Stats.ReportIntervalSecs != 60 || c.Stats.Retention.D() != 720*time.Hour {
		t.Errorf("stats defaults wrong: %+v", c.Stats)
	}
	if c.SSHAudit.Retention.D() != 2160*time.Hour || c.AccessEvents.Retention.D() != 168*time.Hour ||
		c.EgressEvents.Retention.D() != 168*time.Hour {
		t.Errorf("audit retention defaults wrong: ssh=%s access=%s egress=%s",
			c.SSHAudit.Retention.D(), c.AccessEvents.Retention.D(), c.EgressEvents.Retention.D())
	}
}

func TestOverride(t *testing.T) {
	c, err := Load(writeFile(t, minimal+`
listen: 0.0.0.0:9000
trusted_proxies: [10.0.0.1, 10.1.0.0/16]
self_service:
  renew_period: 24h
stats:
  report_interval_secs: 30
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "0.0.0.0:9000" || c.SelfService.RenewPeriod.D() != 24*time.Hour || c.Stats.ReportIntervalSecs != 30 {
		t.Errorf("override failed: %+v", c)
	}
	if len(c.TrustedProxies) != 2 {
		t.Errorf("proxies: %v", c.TrustedProxies)
	}
	// untouched default survives partial section
	if c.SelfService.ExpireCheckInterval.D() != time.Hour {
		t.Errorf("partial section lost defaults")
	}
}

func TestInvalid(t *testing.T) {
	cases := map[string]string{
		"bad duration":   minimal + "auth:\n  code_ttl: five\n",
		"missing domain": "auth:\n  send_code_url: https://x/y\n",
		"missing url":    "auth:\n  email_domain: example.com\n",
		"bad proxy":      minimal + "trusted_proxies: [notanip]\n",
		"bad admin":      "auth:\n  admin_itcode: 'a b'\n  email_domain: e.com\n  send_code_url: https://x\n",
		"bad code len":   "auth:\n  code_length: 2\n  email_domain: e.com\n  send_code_url: https://x\n",
		"unknown field":  minimal + "bogus: 1\n",
	}
	for name, body := range cases {
		if _, err := Load(writeFile(t, body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
