package web

import (
	"net/http"
	"net/netip"

	"github.com/wjzhangq/portguards/internal/store"
)

// sampleEvents serves GET /clients/{id}/sample-events.
func (s *Server) sampleEvents(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	f, err := sampleFilter(r)
	if err != nil {
		return err
	}
	events, total, err := s.Store.QuerySampleEvents(r.Context(), c.ID, f)
	if err != nil {
		return err
	}
	dropped, at, err := s.Store.SampleOverflow(r.Context(), c.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": total, "dropped": dropped, "dropped_at": nullTime(at), "events": events,
	})
	return nil
}

func sampleFilter(r *http.Request) (store.SampleFilter, error) {
	f := store.SampleFilter{IP: r.URL.Query().Get("ip")}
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
