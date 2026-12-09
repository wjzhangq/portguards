package policy

import "time"

// list returns the rule list of kind for pp.
func list(pp *Port, kind string) *[]Rule {
	if kind == "blacklist" {
		return &pp.Blacklist
	}
	return &pp.Whitelist
}

func checkKind(p *Policy, a Args) error {
	mode := p.EffectiveMode(a.Port)
	switch a.Kind {
	case "whitelist":
		if mode != Deny {
			return Errf(CodeInvalidArgument, "port %d is %s, whitelist requires deny mode", a.Port, mode)
		}
	case "blacklist":
		if mode != Monitor {
			return Errf(CodeInvalidArgument, "port %d is %s, blacklist requires monitor mode", a.Port, mode)
		}
	default:
		return Errf(CodeInvalidArgument, "invalid kind %q", a.Kind)
	}
	return nil
}

func listAdd(p *Policy, a Args, o Opts) error {
	if err := checkKind(p, a); err != nil {
		return err
	}
	if a.Target == nil {
		return Errf(CodeInvalidArgument, "target is required")
	}
	t, err := a.Target.Normalize()
	if err != nil {
		return err
	}
	r := Rule{Target: t, Comment: a.Comment}
	if a.TTLSecs != nil || o.ExpiresAt != nil {
		if a.Kind != "blacklist" {
			return Errf(CodeInvalidArgument, "ttl_secs is only valid for blacklist rules")
		}
		var exp time.Time
		if o.ExpiresAt != nil {
			exp = o.ExpiresAt.UTC()
		} else {
			if *a.TTLSecs <= 0 {
				return Errf(CodeInvalidArgument, "ttl_secs must be > 0")
			}
			exp = o.Now.UTC().Add(time.Duration(*a.TTLSecs) * time.Second).Truncate(time.Second)
		}
		r.ExpiresAt = &exp
	}
	pp := ensurePort(p, a.Port)
	l := list(pp, a.Kind)
	if len(*l) >= MaxRules {
		return Errf(CodeInvalidArgument, "port %d %s exceeds %d rules", a.Port, a.Kind, MaxRules)
	}
	*l = append(*l, r)
	return nil
}

func listRm(p *Policy, a Args) error {
	if a.Kind != "whitelist" && a.Kind != "blacklist" {
		return Errf(CodeInvalidArgument, "invalid kind %q", a.Kind)
	}
	if a.Sel == nil {
		return Errf(CodeInvalidArgument, "sel is required")
	}
	pp := p.Port(a.Port)
	if pp == nil {
		return Errf(CodeNotFound, "port %d %s has no such rule", a.Port, a.Kind)
	}
	l := list(pp, a.Kind)
	idx := FindRule(*l, *a.Sel)
	if idx < 0 {
		return Errf(CodeNotFound, "port %d %s has no such rule", a.Port, a.Kind)
	}
	*l = append((*l)[:idx:idx], (*l)[idx+1:]...)
	if len(*l) == 0 {
		*l = nil
	}
	return nil
}

// FindRule returns the 0-based position selected by sel, or -1.
func FindRule(rules []Rule, sel Selector) int {
	if sel.Value != nil {
		for i, r := range rules {
			if r.Target.Equal(*sel.Value) {
				return i
			}
		}
		return -1
	}
	if sel.Index >= 1 && sel.Index <= len(rules) {
		return sel.Index - 1
	}
	return -1
}
