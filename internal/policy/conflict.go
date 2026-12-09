package policy

import "time"

// conflict reports an error if normalized target t duplicates or overlaps
// any normalized target in prev.
func conflict(port int, kind string, t Target, prev []Target) error {
	tp, isIP := t.Prefix()
	for _, o := range prev {
		if o == t {
			return Errf(CodeInvalidArgument, "port %d %s: duplicate rule %s", port, kind, t)
		}
		if op, ok := o.Prefix(); ok && isIP && op.Overlaps(tp) {
			return Errf(CodeInvalidArgument, "port %d %s: %s overlaps existing rule %s", port, kind, t, o.IP)
		}
	}
	return nil
}

// DropExpired removes expired blacklist rules and returns a warning per rule.
func DropExpired(p *Policy, now time.Time) []string {
	var warnings []string
	for i := range p.Ports {
		pp := &p.Ports[i]
		kept := pp.Blacklist[:0:0]
		for _, r := range pp.Blacklist {
			if r.ExpiresAt != nil && !r.ExpiresAt.After(now) {
				warnings = append(warnings, "port "+itoa(pp.Port)+" blacklist: dropped expired "+r.String())
				continue
			}
			kept = append(kept, r)
		}
		if len(pp.Blacklist) > 0 {
			pp.Blacklist = kept
		}
	}
	return warnings
}
