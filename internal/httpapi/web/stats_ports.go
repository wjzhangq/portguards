package web

import (
	"context"
	"encoding/json"
	"time"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/reports"
	"github.com/wjzhangq/portguards/internal/store"
)

// portAccess is one port on the current inventory, with its latest access time.
type portAccess struct {
	Port int
	Last time.Time
}

// currentPortAccess is the same port set the ports page shows.
// A policy that cannot be parsed yields no extra ports and does not fail stats.
func (s *Server) currentPortAccess(ctx context.Context, c *store.Client) ([]portAccess, error) {
	listens, err := s.Store.PortListens(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	sampled, err := s.Store.LatestAccessByPort(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	if snap := s.Hub.PortsSnapshot(c.ID); len(snap) > 0 {
		body := livePortsBody(snap, nil, nil, policy.PortExec{})
		stampLivePorts(body, listens, sampled)
		rows, _ := body["ports"].([]map[string]json.RawMessage)
		return stampsFromLive(rows), nil
	}
	p, err := policy.Parse(c.Policy)
	if err != nil {
		return nil, nil
	}
	rows := withServerListen(ServerPortRows(p, hub.ClientCtx(c).Protected), listens, sampled)
	return stampsFromRows(rows), nil
}

func stampsFromLive(rows []map[string]json.RawMessage) []portAccess {
	out := make([]portAccess, 0, len(rows))
	for _, row := range rows {
		var last time.Time
		json.Unmarshal(row["last_access"], &last)
		out = append(out, portAccess{Port: rawInt(row["port"]), Last: last})
	}
	return out
}

func stampsFromRows(rows []PortRow) []portAccess {
	out := make([]portAccess, 0, len(rows))
	for _, row := range rows {
		var last time.Time
		if row.LastAccess != nil {
			last = *row.LastAccess
		}
		out = append(out, portAccess{Port: row.Port, Last: last})
	}
	return out
}

// fillPortSeries adds inventory ports that have no counter samples.
// only limits the fill to one port; zero means every current port.
func fillPortSeries(series []reports.Series, ports []portAccess, only int) []reports.Series {
	by := map[int]int{}
	for i := range series {
		by[series[i].Port] = i
	}
	for _, p := range ports {
		if only != 0 && p.Port != only {
			continue
		}
		i, ok := by[p.Port]
		if !ok {
			series = append(series, reports.Series{Port: p.Port, Points: []reports.Point{}})
			i = len(series) - 1
			by[p.Port] = i
		}
		if !p.Last.IsZero() {
			series[i].LastAccess = p.Last.UTC()
		}
	}
	sortSeries(series)
	return series
}

func sortSeries(series []reports.Series) {
	for i := 1; i < len(series); i++ {
		for j := i; j > 0 && seriesBefore(series[j], series[j-1]); j-- {
			series[j], series[j-1] = series[j-1], series[j]
		}
	}
}

func seriesBefore(a, b reports.Series) bool {
	az, bz := a.LastAccess.IsZero(), b.LastAccess.IsZero()
	if az != bz {
		return !az
	}
	if !az && !a.LastAccess.Equal(b.LastAccess) {
		return a.LastAccess.After(b.LastAccess)
	}
	return a.Port < b.Port
}

func trimStats(series []reports.Series, from time.Time) []reports.Series {
	for i := range series {
		kept := series[i].Points[:0]
		for _, p := range series[i].Points {
			if !p.TS.Before(from) {
				kept = append(kept, p)
			}
		}
		series[i].Points = kept
	}
	return series
}
