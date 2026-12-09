// Package selfservice implements user self-service access requests (PRD §5).
package selfservice

import (
	"sync"
	"time"

	"github.com/wjzhangq/portguards/internal/policy"
)

// MacTable is the in-memory ip -> (mac, last seen) map built from samples.
type MacTable struct {
	mu     sync.Mutex
	maxAge time.Duration
	m      map[string]macEntry
}

type macEntry struct {
	mac  string
	seen time.Time
}

func NewMacTable(maxAge time.Duration) *MacTable {
	return &MacTable{maxAge: maxAge, m: map[string]macEntry{}}
}

// Observe records a sample; empty or invalid MACs and older sightings are ignored.
func (t *MacTable) Observe(ip, mac string, seen time.Time) {
	if mac == "" {
		return
	}
	mac, err := policy.NormalizeMAC(mac)
	if err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.m[ip]; ok && !seen.After(e.seen) {
		return
	}
	t.m[ip] = macEntry{mac: mac, seen: seen}
}

// Lookup returns the most recently seen MAC for ip unless it is stale.
func (t *MacTable) Lookup(ip string, now time.Time) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.m[ip]
	if !ok || now.Sub(e.seen) > t.maxAge {
		return "", false
	}
	return e.mac, true
}

// Sweep drops entries not seen within maxAge.
func (t *MacTable) Sweep(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for ip, e := range t.m {
		if now.Sub(e.seen) > t.maxAge {
			delete(t.m, ip)
		}
	}
}

func (t *MacTable) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.m)
}
