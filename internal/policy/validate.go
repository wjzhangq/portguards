package policy

import (
	"slices"
	"strconv"
)

// Ctx carries client-local constraints the server must respect.
type Ctx struct {
	Protected []int
}

func (c Ctx) IsProtected(port int) bool { return slices.Contains(c.Protected, port) }

// Validate checks the whole policy with the client's rules.
func Validate(p Policy, ctx Ctx) error {
	if !p.DefaultMode.Valid() {
		return Errf(CodeInvalidArgument, "invalid default_mode %q", p.DefaultMode)
	}
	gw := map[string]bool{}
	for _, m := range p.GatewayMACs {
		n, err := NormalizeMAC(m)
		if err != nil {
			return err
		}
		gw[n] = true
	}
	if p.Sample != nil && p.Sample.Rate != nil && *p.Sample.Rate < 0 {
		return Errf(CodeInvalidArgument, "sample.rate must be >= 0")
	}
	// Validate host-level lists (no mode coupling, both can coexist)
	if err := validateHostLists(p, gw); err != nil {
		return err
	}
	seen := map[int]bool{}
	for i := range p.Ports {
		pp := &p.Ports[i]
		if seen[pp.Port] {
			return Errf(CodeInvalidArgument, "duplicate port %d", pp.Port)
		}
		seen[pp.Port] = true
		if err := validatePort(pp, p.EffectiveMode(pp.Port), gw, ctx); err != nil {
			return err
		}
	}
	return nil
}

// validateHostLists checks the host-wide public lists. They carry no mode
// coupling: a host may hold a public whitelist and a public blacklist at the
// same time, and both keep applying across port mode changes.
func validateHostLists(p Policy, gw map[string]bool) error {
	for _, kind := range []string{"whitelist", "blacklist"} {
		if err := checkList(hostLabel(kind), kind, *hostList(&p, kind), gw, false); err != nil {
			return err
		}
	}
	return nil
}

func validatePort(pp *Port, mode Mode, gw map[string]bool, ctx Ctx) error {
	if pp.Port < 1 || pp.Port > 65535 {
		return Errf(CodeInvalidArgument, "port %d out of range 1-65535", pp.Port)
	}
	if pp.Mode != "" && !pp.Mode.Valid() {
		return Errf(CodeInvalidArgument, "port %d: invalid mode %q", pp.Port, pp.Mode)
	}
	if pp.Mode == Deny && ctx.IsProtected(pp.Port) {
		return Errf(CodeProtectedPort, "port %d is protected and cannot be deny", pp.Port)
	}
	if len(pp.Whitelist) > 0 && len(pp.Blacklist) > 0 {
		return Errf(CodeInvalidArgument, "port %d has both whitelist and blacklist", pp.Port)
	}
	if len(pp.Whitelist) > 0 && mode != Deny {
		return Errf(CodeInvalidArgument, "port %d: whitelist requires deny mode, mode is %s", pp.Port, mode)
	}
	if len(pp.Blacklist) > 0 && mode != Monitor {
		return Errf(CodeInvalidArgument, "port %d: blacklist requires monitor mode, mode is %s", pp.Port, mode)
	}
	if pp.MacOnly && mode != Deny {
		return Errf(CodeInvalidArgument, "port %d: mac_only is only valid for deny ports", pp.Port)
	}
	if pp.Sampling != nil {
		if mode != Monitor {
			return Errf(CodeInvalidArgument, "port %d: sampling is only valid for monitor ports", pp.Port)
		}
		if pp.Sampling.Rate != nil && *pp.Sampling.Rate < 0 {
			return Errf(CodeInvalidArgument, "port %d: sampling rate must be >= 0", pp.Port)
		}
	}
	list, kind := pp.Whitelist, "whitelist"
	if len(pp.Blacklist) > 0 {
		list, kind = pp.Blacklist, "blacklist"
	}
	if len(list) > MaxRules {
		return Errf(CodeInvalidArgument, "port %d %s exceeds %d rules", pp.Port, kind, MaxRules)
	}
	norm := make([]Target, 0, len(list))
	for _, r := range list {
		t, err := checkRule(pp, kind, r, gw)
		if err != nil {
			return err
		}
		norm = append(norm, t)
	}
	return checkConflicts(portLabel(pp.Port, kind), norm)
}

// checkList validates one rule list and its internal conflicts.
// label describes the list for error messages (e.g., "port 8080 whitelist").
func checkList(label, kind string, list []Rule, gw map[string]bool, macOnly bool) error {
	if len(list) > MaxRules {
		return Errf(CodeInvalidArgument, "%s exceeds %d rules", label, MaxRules)
	}
	norm := make([]Target, 0, len(list))
	for _, r := range list {
		t, err := checkRuleWithLabel(label, kind, r, gw, macOnly)
		if err != nil {
			return err
		}
		norm = append(norm, t)
	}
	return checkConflicts(label, norm)
}

// checkRule validates one rule and returns its normalized target.
func checkRule(pp *Port, kind string, r Rule, gw map[string]bool) (Target, error) {
	t, err := r.Target.Normalize()
	if err != nil {
		return t, Errf(CodeInvalidArgument, "port %d %s: %s", pp.Port, kind, err.(*Error).Message)
	}
	if len(r.Comment) > MaxCommentLen {
		return t, Errf(CodeInvalidArgument, "port %d %s: comment exceeds %d bytes", pp.Port, kind, MaxCommentLen)
	}
	if r.ExpiresAt != nil && kind != "blacklist" {
		return t, Errf(CodeInvalidArgument, "port %d: expires_at is only valid for blacklist rules", pp.Port)
	}
	if t.MAC != "" && gw[t.MAC] {
		return t, Errf(CodeInvalidArgument, "port %d %s: %s is a gateway MAC", pp.Port, kind, t.MAC)
	}
	if t.IP != "" && pp.MacOnly {
		return t, Errf(CodeInvalidArgument, "port %d is mac_only, IP rule %s not allowed", pp.Port, t.IP)
	}
	return t, nil
}

// checkRuleWithLabel is like checkRule but uses a label prefix instead of a Port.
func checkRuleWithLabel(label, kind string, r Rule, gw map[string]bool, macOnly bool) (Target, error) {
	t, err := r.Target.Normalize()
	if err != nil {
		return t, Errf(CodeInvalidArgument, "%s: %s", label, err.(*Error).Message)
	}
	if len(r.Comment) > MaxCommentLen {
		return t, Errf(CodeInvalidArgument, "%s: comment exceeds %d bytes", label, MaxCommentLen)
	}
	if r.ExpiresAt != nil && kind != "blacklist" {
		return t, Errf(CodeInvalidArgument, "%s: expires_at is only valid for blacklist rules", label)
	}
	if t.MAC != "" && gw[t.MAC] {
		return t, Errf(CodeInvalidArgument, "%s: %s is a gateway MAC", label, t.MAC)
	}
	if t.IP != "" && macOnly {
		return t, Errf(CodeInvalidArgument, "%s: IP rule %s not allowed", label, t.IP)
	}
	return t, nil
}

// portLabel and hostLabel name a rule list in error messages.
func portLabel(port int, kind string) string { return "port " + itoa(port) + " " + kind }

func hostLabel(kind string) string { return "public " + kind }

func itoa(n int) string { return strconv.Itoa(n) }
