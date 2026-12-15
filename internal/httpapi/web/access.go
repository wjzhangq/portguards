package web

import (
	"net/http"
	"net/netip"

	"github.com/wjzhangq/portguards/internal/store"
)

var accessKinds = map[string]bool{
	"blacklist_drop": true, "whitelist_miss": true, "whitelist_accept": true,
}

// accessEvents serves GET /clients/{id}/access-events.
func (s *Server) accessEvents(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	f, err := accessFilter(r)
	if err != nil {
		return err
	}
	events, total, err := s.Store.QueryAccessEvents(r.Context(), c.ID, f)
	if err != nil {
		return err
	}
	dropped, at, err := s.Store.AccessOverflow(r.Context(), c.ID)
	if err != nil {
		return err
	}
	health, ok, err := s.Store.SamplingHealth(r.Context(), c.ID)
	if err != nil {
		return err
	}
	var sampling any
	if ok {
		sampling = health
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": total, "dropped": dropped, "dropped_at": nullTime(at), "events": events,
		"sampling_health": sampling,
	})
	return nil
}

func accessFilter(r *http.Request) (store.AccessFilter, error) {
	q := r.URL.Query()
	f := store.AccessFilter{Kind: q.Get("kind"), IP: q.Get("ip")}
	if f.Kind != "" && !accessKinds[f.Kind] {
		return f, badRequest("kind 必须是 blacklist_drop、whitelist_miss 或 whitelist_accept")
	}
	if f.IP != "" {
		ip, err := netip.ParseAddr(f.IP)
		if err != nil || !ip.Unmap().Is4() {
			return f, badRequest("ip 必须是 IPv4 地址")
		}
		f.IP = ip.Unmap().String()
	}
	var err error
	if f.Port, err = queryInt(r, "port", 0); err != nil {
		return f, err
	}
	if f.Port < 0 || f.Port > 65535 {
		return f, badRequest("端口必须在 1-65535")
	}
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
