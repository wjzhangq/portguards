package web

import (
	"encoding/json"

	"github.com/wjzhangq/portguards/internal/store"
)

func stampSessionMaps(body map[string]any, rows []store.SessionPort) {
	ports, ok := body["ports"].([]map[string]json.RawMessage)
	if !ok {
		return
	}
	by := sessionIndex(rows)
	for _, row := range ports {
		sp, ok := by[rawInt(row["port"])]
		if !ok {
			continue
		}
		row["tcp_established"] = rawInt64(sp.TCPEstablished)
		row["udp_flows"] = rawInt64(sp.UDP)
		row["session_sources"] = rawInt64(sp.Sources)
	}
}

func withSessions(rows []PortRow, sessions []store.SessionPort) []PortRow {
	by := sessionIndex(sessions)
	for i := range rows {
		sp, ok := by[rows[i].Port]
		if !ok {
			continue
		}
		rows[i].TCPEstablished = i64ptr(sp.TCPEstablished)
		rows[i].UDPFlows = i64ptr(sp.UDP)
		rows[i].SessionSources = i64ptr(sp.Sources)
	}
	return rows
}

func sessionIndex(rows []store.SessionPort) map[int]store.SessionPort {
	by := map[int]store.SessionPort{}
	for _, row := range rows {
		by[row.Port] = row
	}
	return by
}

func rawInt64(n int64) json.RawMessage {
	b, _ := json.Marshal(n)
	return b
}

func i64ptr(n int64) *int64 { return &n }
