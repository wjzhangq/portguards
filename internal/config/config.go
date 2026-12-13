// Package config loads and validates the server configuration file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

// ItcodeRe is the allowed format for login names.
var ItcodeRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Duration wraps time.Duration with YAML support for Go duration strings.
type Duration time.Duration

func (d Duration) D() time.Duration { return time.Duration(d) }

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := time.ParseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", n.Value, err)
	}
	*d = Duration(v)
	return nil
}

type Auth struct {
	AdminItcode        string   `yaml:"admin_itcode"`
	EmailDomain        string   `yaml:"email_domain"`
	SendCodeURL        string   `yaml:"send_code_url"`
	CodeLength         int      `yaml:"code_length"`
	CodeTTL            Duration `yaml:"code_ttl"`
	CodeResendInterval Duration `yaml:"code_resend_interval"`
	CodeMaxAttempts    int      `yaml:"code_max_attempts"`
	SessionTTL         Duration `yaml:"session_ttl"`
}

type SelfService struct {
	RenewPeriod         Duration `yaml:"renew_period"`
	ExpireCheckInterval Duration `yaml:"expire_check_interval"`
	MacLookupInterval   Duration `yaml:"mac_lookup_interval"`
	MacLookupMaxAge     Duration `yaml:"mac_lookup_max_age"`
}

type Stats struct {
	ReportIntervalSecs int      `yaml:"report_interval_secs"`
	Retention          Duration `yaml:"retention"`
}

// SSHAudit configures storage of SSH login events (protocol.md 7.5).
type SSHAudit struct {
	Retention Duration `yaml:"retention"`
}

// AccessEvents configures storage of sampled port-access events (protocol.md 7.6).
type AccessEvents struct {
	Retention Duration `yaml:"retention"`
}

// EgressEvents configures storage of outbound anomaly alerts (protocol.md 7.7).
type EgressEvents struct {
	Retention Duration `yaml:"retention"`
}

type Config struct {
	Listen         string       `yaml:"listen"`
	Database       string       `yaml:"database"`
	TrustedProxies []string     `yaml:"trusted_proxies"`
	LogLevel       string       `yaml:"log_level"`
	Auth           Auth         `yaml:"auth"`
	SelfService    SelfService  `yaml:"self_service"`
	Stats          Stats        `yaml:"stats"`
	SSHAudit       SSHAudit     `yaml:"ssh_audit"`
	AccessEvents   AccessEvents `yaml:"access_events"`
	EgressEvents   EgressEvents `yaml:"egress_events"`
}

// Default returns a config populated with PRD section 10 defaults.
func Default() Config {
	return Config{
		Listen:         "127.0.0.1:8080",
		Database:       "./data/portguard.db",
		TrustedProxies: []string{"127.0.0.1"},
		LogLevel:       "info",
		Auth: Auth{
			AdminItcode:        "admin",
			CodeLength:         6,
			CodeTTL:            Duration(5 * time.Minute),
			CodeResendInterval: Duration(60 * time.Second),
			CodeMaxAttempts:    5,
			SessionTTL:         Duration(168 * time.Hour),
		},
		SelfService: SelfService{
			RenewPeriod:         Duration(8760 * time.Hour),
			ExpireCheckInterval: Duration(time.Hour),
			MacLookupInterval:   Duration(5 * time.Minute),
			MacLookupMaxAge:     Duration(168 * time.Hour),
		},
		Stats:        Stats{ReportIntervalSecs: 60, Retention: Duration(720 * time.Hour)},
		SSHAudit:     SSHAudit{Retention: Duration(2160 * time.Hour)},
		AccessEvents: AccessEvents{Retention: Duration(168 * time.Hour)},
		EgressEvents: EgressEvents{Retention: Duration(168 * time.Hour)},
	}
}

// Load reads the file at path, applies defaults and validates the result.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := Default()
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}
