package reports

import (
	"testing"
	"time"

	"github.com/wjzhangq/portguards/internal/store"
)

func TestRates(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)
	row := func(port int, sec int, boot string, a, d, b int64) store.StatRow {
		return store.StatRow{Port: port, TS: t0.Add(time.Duration(sec) * time.Second), BootID: boot, Allowed: a, Dropped: d, Blacklisted: b}
	}
	series := Rates([]store.StatRow{
		row(80, 0, "b1", 100, 10, 0),
		row(80, 60, "b1", 160, 16, 0), // +60 / 60s = 1/s
		row(80, 120, "b2", 30, 0, 6),  // reboot: counts from 0
		row(80, 180, "b2", 20, 3, 6),  // counter went down: reset
		row(81, 0, "b1", 5, 0, 0),
		row(81, 30, "b1", 35, 0, 0),
	})
	if len(series) != 2 || series[0].Port != 80 || series[1].Port != 81 {
		t.Fatalf("%+v", series)
	}
	p := series[0].Points
	if len(p) != 3 {
		t.Fatalf("points: %+v", p)
	}
	if p[0].Allowed != 1 || p[0].Dropped != 0.1 || !p[0].TS.Equal(t0.Add(60*time.Second)) {
		t.Errorf("p0 %+v", p[0])
	}
	if p[1].Allowed != 0.5 || p[1].Blacklisted != 0.1 {
		t.Errorf("reboot p1 %+v", p[1])
	}
	if p[2].Allowed != 20.0/60 || p[2].Dropped != 0.05 || p[2].Blacklisted != 0.1 {
		t.Errorf("reset p2 %+v", p[2])
	}
	if series[1].Points[0].Allowed != 1 {
		t.Errorf("port 81 %+v", series[1].Points)
	}
}
