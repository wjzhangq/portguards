package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
)

// Validate checks required fields and value ranges.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if c.Listen == "" {
		add("listen is required")
	}
	if c.Database == "" {
		add("database is required")
	}
	for _, p := range c.TrustedProxies {
		if _, err := ParsePrefix(p); err != nil {
			add("trusted_proxies: %v", err)
		}
	}
	a := c.Auth
	if !ItcodeRe.MatchString(a.AdminItcode) {
		add("auth.admin_itcode %q is not a valid itcode", a.AdminItcode)
	}
	if a.EmailDomain == "" {
		add("auth.email_domain is required")
	}
	if u, err := url.Parse(a.SendCodeURL); a.SendCodeURL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		add("auth.send_code_url must be an http(s) URL")
	}
	if a.CodeLength < 4 || a.CodeLength > 12 {
		add("auth.code_length must be between 4 and 12")
	}
	if a.CodeMaxAttempts < 1 {
		add("auth.code_max_attempts must be >= 1")
	}
	for name, d := range map[string]Duration{
		"auth.code_ttl": a.CodeTTL, "auth.session_ttl": a.SessionTTL,
		"self_service.renew_period":          c.SelfService.RenewPeriod,
		"self_service.expire_check_interval": c.SelfService.ExpireCheckInterval,
		"self_service.mac_lookup_interval":   c.SelfService.MacLookupInterval,
		"self_service.mac_lookup_max_age":    c.SelfService.MacLookupMaxAge,
		"stats.retention":                    c.Stats.Retention,
		"ssh_audit.retention":                c.SSHAudit.Retention,
		"access_events.retention":            c.AccessEvents.Retention,
		"egress_events.retention":            c.EgressEvents.Retention,
	} {
		if d <= 0 {
			add("%s must be positive", name)
		}
	}
	if a.CodeResendInterval < 0 {
		add("auth.code_resend_interval must not be negative")
	}
	if c.Stats.ReportIntervalSecs < 1 {
		add("stats.report_interval_secs must be >= 1")
	}
	return errors.Join(errs...)
}

// ParsePrefix accepts a bare IP or a CIDR prefix.
func ParsePrefix(s string) (netip.Prefix, error) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("invalid address %q", s)
	}
	return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
}
