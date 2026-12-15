package web

import (
	"net/http"
	"net/netip"

	"github.com/wjzhangq/portguards/internal/store"
)

var egressKinds = map[string]bool{
	"ssh_brute_force": true, "long_conn": true,
}

// egressEvents serves GET /clients/{id}/egress-events.
// kind=long_conn returns one row per destination instead of every alert.
func (s *Server) egressEvents(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	f, err := egressFilter(r)
	if err != nil {
		return err
	}
	if f.Kind == "long_conn" {
		return s.writeLongConns(w, r, c.ID, f, true)
	}
	events, total, err := s.Store.QueryEgressEvents(r.Context(), c.ID, f)
	if err != nil {
		return err
	}
	return s.writeEgressEvents(w, r, c.ID, events, total, true)
}

// listEgress serves GET /egress-events for every machine.
func (s *Server) listEgress(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	f, err := egressFilter(r)
	if err != nil {
		return err
	}
	id := r.URL.Query().Get("client_id")
	if f.Kind == "long_conn" {
		return s.writeLongConns(w, r, id, f, false)
	}
	events, total, err := s.Store.QueryEgressFeed(r.Context(), id, f)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "events": events})
	return nil
}

func (s *Server) writeLongConns(w http.ResponseWriter, r *http.Request, clientID string, f store.EgressFilter, overflow bool) error {
	groups, total, err := s.Store.QueryLongConns(r.Context(), clientID, f)
	if err != nil {
		return err
	}
	body := map[string]any{"total": total, "groups": groups}
	if overflow {
		if err := s.putOverflow(r, clientID, body); err != nil {
			return err
		}
		if err := s.putSummary(r, clientID, body); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusOK, body)
	return nil
}

func (s *Server) writeEgressEvents(w http.ResponseWriter, r *http.Request, clientID string, events []store.EgressEvent, total int, overflow bool) error {
	body := map[string]any{"total": total, "events": events}
	if overflow {
		if err := s.putOverflow(r, clientID, body); err != nil {
			return err
		}
		if err := s.putSummary(r, clientID, body); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusOK, body)
	return nil
}

func (s *Server) putSummary(r *http.Request, clientID string, body map[string]any) error {
	sum, ok, err := s.Store.EgressSummary(r.Context(), clientID)
	if err != nil {
		return err
	}
	if !ok {
		body["summary"] = nil
		return nil
	}
	body["summary"] = sum
	return nil
}

func (s *Server) putOverflow(r *http.Request, clientID string, body map[string]any) error {
	dropped, at, err := s.Store.EgressOverflow(r.Context(), clientID)
	if err != nil {
		return err
	}
	body["dropped"] = dropped
	body["dropped_at"] = nullTime(at)
	return nil
}

func egressFilter(r *http.Request) (store.EgressFilter, error) {
	q := r.URL.Query()
	f := store.EgressFilter{Kind: q.Get("kind"), Dst: q.Get("dst")}
	if f.Kind != "" && !egressKinds[f.Kind] {
		return f, badRequest("kind 必须是 ssh_brute_force 或 long_conn")
	}
	if f.Dst != "" {
		ip, err := netip.ParseAddr(f.Dst)
		if err != nil || !ip.Unmap().Is4() {
			return f, badRequest("dst 必须是 IPv4 地址")
		}
		f.Dst = ip.Unmap().String()
	}
	var err error
	if f.From, err = queryTime(r, "from"); err != nil {
		return f, err
	}
	if f.To, err = queryTime(r, "to"); err != nil {
		return f, err
	}
	if f.Limit, err = queryInt(r, "limit", 50); err != nil {
		return f, err
	}
	f.Offset, err = queryInt(r, "offset", 0)
	return f, err
}
