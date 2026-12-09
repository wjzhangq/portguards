package policy

import (
	"encoding/binary"
	"sort"
	"time"
)

type span struct {
	lo, hi uint32
	t      Target
}

// checkConflicts reports duplicate MACs and overlapping IP ranges among
// normalized targets in O(n log n) with an interval sweep.
func checkConflicts(port int, kind string, ts []Target) error {
	macs := map[string]bool{}
	spans := make([]span, 0, len(ts))
	for _, t := range ts {
		if t.MAC != "" {
			if macs[t.MAC] {
				return Errf(CodeInvalidArgument, "port %d %s: duplicate rule %s", port, kind, t)
			}
			macs[t.MAC] = true
			continue
		}
		p, _ := t.Prefix()
		b := p.Addr().As4()
		lo := binary.BigEndian.Uint32(b[:])
		spans = append(spans, span{lo, lo | (1<<(32-p.Bits()) - 1), t})
	}
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })
	for i := 1; i < len(spans); i++ {
		prev, cur := spans[i-1], spans[i]
		if cur.lo <= prev.hi {
			if cur.t == prev.t {
				return Errf(CodeInvalidArgument, "port %d %s: duplicate rule %s", port, kind, cur.t)
			}
			return Errf(CodeInvalidArgument, "port %d %s: %s overlaps existing rule %s", port, kind, cur.t, prev.t)
		}
		if prev.hi > cur.hi {
			spans[i].hi = prev.hi // keep the running maximum end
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
