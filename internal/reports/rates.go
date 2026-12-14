// Package reports handles client reports: stats history, events and the
// derived rate series.
package reports

import (
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

// Point is a per-second rate over the interval ending at TS.
type Point struct {
	TS          time.Time `json:"ts"`
	Allowed     float64   `json:"allowed"`
	Dropped     float64   `json:"dropped"`
	Blacklisted float64   `json:"blacklisted"`
}

type Series struct {
	Port       int       `json:"port"`
	LastAccess time.Time `json:"last_access,omitempty"`
	Points     []Point   `json:"points"`
}

// Rates turns cumulative counters (ordered by port, then time) into rates.
// A changed boot_id or any decreasing counter means the client counters were
// reset, so the new values count from zero.
func Rates(rows []store.StatRow) []Series {
	var out []Series
	for i := 0; i < len(rows); i++ {
		cur := rows[i]
		if i == 0 || rows[i-1].Port != cur.Port {
			out = append(out, Series{Port: cur.Port, Points: []Point{}})
			continue
		}
		prev := rows[i-1]
		dt := cur.TS.Sub(prev.TS).Seconds()
		if dt <= 0 {
			continue
		}
		reset := cur.BootID != prev.BootID || cur.Allowed < prev.Allowed || cur.Dropped < prev.Dropped ||
			cur.Blacklisted < prev.Blacklisted
		da, dd, db := cur.Allowed-prev.Allowed, cur.Dropped-prev.Dropped, cur.Blacklisted-prev.Blacklisted
		if reset {
			da, dd, db = cur.Allowed, cur.Dropped, cur.Blacklisted
		}
		s := &out[len(out)-1]
		s.Points = append(s.Points, Point{TS: cur.TS, Allowed: float64(da) / dt, Dropped: float64(dd) / dt,
			Blacklisted: float64(db) / dt})
	}
	return out
}
