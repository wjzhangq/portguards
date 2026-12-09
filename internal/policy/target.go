package policy

import (
	"net"
	"net/netip"
	"strings"
)

// Normalize validates the target and returns its canonical form
// (lower-case colon MAC, canonical IPv4 or CIDR).
func (t Target) Normalize() (Target, error) {
	switch {
	case t.IP != "" && t.MAC != "":
		return t, Errf(CodeInvalidArgument, "target must have exactly one of ip or mac")
	case t.IP != "":
		ip, err := NormalizeIP(t.IP)
		return Target{IP: ip}, err
	case t.MAC != "":
		mac, err := NormalizeMAC(t.MAC)
		return Target{MAC: mac}, err
	}
	return t, Errf(CodeInvalidArgument, "target must have ip or mac")
}

// NormalizeIP accepts an IPv4 address or CIDR with no host bits set.
func NormalizeIP(s string) (string, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil || !p.Addr().Is4() {
			return "", Errf(CodeInvalidArgument, "invalid IPv4 CIDR %q", s)
		}
		if p.Masked() != p {
			return "", Errf(CodeInvalidArgument, "CIDR %q has host bits set", s)
		}
		return p.String(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return "", Errf(CodeInvalidArgument, "invalid IPv4 address %q", s)
	}
	return a.String(), nil
}

// NormalizeMAC accepts a 48-bit MAC with ':' or '-' separators.
func NormalizeMAC(s string) (string, error) {
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 {
		return "", Errf(CodeInvalidArgument, "invalid MAC %q", s)
	}
	return hw.String(), nil
}

// Prefix returns the target IP as a prefix (a bare address is /32).
func (t Target) Prefix() (netip.Prefix, bool) {
	if t.IP == "" {
		return netip.Prefix{}, false
	}
	if p, err := netip.ParsePrefix(t.IP); err == nil {
		return p.Masked(), true
	}
	a, err := netip.ParseAddr(t.IP)
	if err != nil {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(a, 32), true
}

// Equal compares two targets after normalization.
func (t Target) Equal(o Target) bool {
	a, err1 := t.Normalize()
	b, err2 := o.Normalize()
	return err1 == nil && err2 == nil && a == b
}

func (t Target) String() string {
	if t.MAC != "" {
		return t.MAC
	}
	return t.IP
}

// Covers returns the first IP rule whose range contains ip.
func Covers(rules []Rule, ip string) (Rule, bool) {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return Rule{}, false
	}
	for _, r := range rules {
		if p, ok := r.Prefix(); ok && p.Contains(a) {
			return r, true
		}
	}
	return Rule{}, false
}

// HasMAC reports whether rules contain the given MAC.
func HasMAC(rules []Rule, mac string) bool {
	for _, r := range rules {
		if r.MAC != "" && r.Target.Equal(Target{MAC: mac}) {
			return true
		}
	}
	return false
}
