// Package policy models the portguard client policy (protocol.md 5.1) and
// applies remote/local commands to it using the same rules as the client.
package policy

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type Mode string

const (
	Deny    Mode = "deny"
	Allow   Mode = "allow"
	Monitor Mode = "monitor"
)

func (m Mode) Valid() bool { return m == Deny || m == Allow || m == Monitor }

const (
	MaxRules      = 10000
	MaxCommentLen = 256
)

// Target is an IPv4 address/CIDR or a MAC address.
type Target struct {
	IP  string `json:"ip,omitempty"`
	MAC string `json:"mac,omitempty"`
}

type Rule struct {
	Target
	Comment   string     `json:"comment,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type Sampling struct {
	Enabled *bool `json:"enabled,omitempty"`
	Rate    *int  `json:"rate,omitempty"`
}

type Port struct {
	Port      int       `json:"port"`
	Mode      Mode      `json:"mode,omitempty"`
	MacOnly   bool      `json:"mac_only,omitempty"`
	Whitelist []Rule    `json:"whitelist,omitempty"`
	Blacklist []Rule    `json:"blacklist,omitempty"`
	Sampling  *Sampling `json:"sampling,omitempty"`
}

type Sample struct {
	MaxSourcesPerPort int    `json:"max_sources_per_port,omitempty"`
	MaxAge            string `json:"max_age,omitempty"`
	Rate              *int   `json:"rate,omitempty"`
}

type Policy struct {
	DefaultMode     Mode     `json:"default_mode"`
	GatewayMACs     []string `json:"gateway_macs,omitempty"`
	Sample          *Sample  `json:"sample,omitempty"`
	Ports           []Port   `json:"ports"`
	PublicWhitelist []Rule   `json:"public_whitelist,omitempty"`
	PublicBlacklist []Rule   `json:"public_blacklist,omitempty"`
}

// Empty returns a policy with no configured ports.
func Empty() Policy { return Policy{DefaultMode: Allow, Ports: []Port{}} }

// Parse decodes a policy JSON document.
func Parse(b []byte) (Policy, error) {
	p := Empty()
	if err := json.Unmarshal(b, &p); err != nil {
		return p, Errf(CodeInvalidArgument, "invalid policy: %v", err)
	}
	if p.Ports == nil {
		p.Ports = []Port{}
	}
	return p, nil
}

// Port returns the configured entry for port n, or nil.
func (p *Policy) Port(n int) *Port {
	for i := range p.Ports {
		if p.Ports[i].Port == n {
			return &p.Ports[i]
		}
	}
	return nil
}

// EffectiveMode returns the configured mode of port n or the default mode.
func (p *Policy) EffectiveMode(n int) Mode {
	if pp := p.Port(n); pp != nil && pp.Mode != "" {
		return pp.Mode
	}
	return p.DefaultMode
}

// Clone returns a deep copy.
func (p Policy) Clone() Policy {
	b, _ := json.Marshal(p)
	out, _ := Parse(b)
	return out
}

// Error carries a protocol error code (protocol.md 2.2).
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

const (
	CodeInvalidArgument = "invalid_argument"
	CodeNeedForce       = "need_force"
	CodeProtectedPort   = "protected_port"
	CodeNotManaged      = "not_managed"
	CodeNotFound        = "not_found"
	CodeUnknownCommand  = "unknown_command"
)

func Errf(code, format string, a ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// IsCode reports whether err is a policy Error with the given code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}
