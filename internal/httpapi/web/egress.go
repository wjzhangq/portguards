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
func (s *Server) egressEvents(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	f, err := egressFilter(r)
	if err != nil {
		return err
	}
	events, total, err := s.Store.QueryEgressEvents(r.Context(), c.ID, f)
	if err != nil {
		return err
	}
	dropped, at, err := s.Store.EgressOverflow(r.Context(), c.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": total, "dropped": dropped, "dropped_at": nullTime(at), "events": events,
	})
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
