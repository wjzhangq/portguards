package web

import (
	"net/http"
	"time"

	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/reports"
	"github.com/wjzhangq/portguards/internal/store"
)

func queryTime(r *http.Request, key string) (time.Time, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, badRequest("参数 " + key + " 必须是 RFC 3339 时间")
	}
	return t, nil
}

// StatsQuery parses port/from/to; shared with the REST API.
func StatsQuery(r *http.Request) (port int, from, to time.Time, err error) {
	if port, err = queryInt(r, "port", 0); err != nil {
		return
	}
	if port < 0 || port > 65535 {
		err = badRequest("端口必须在 1-65535")
		return
	}
	if from, err = queryTime(r, "from"); err != nil {
		return
	}
	to, err = queryTime(r, "to")
	return
}

func (s *Server) clientStats(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	port, from, to, err := StatsQuery(r)
	if err != nil {
		return err
	}
	if from.IsZero() {
		from = time.Now().Add(-24 * time.Hour)
	}
	// include one earlier sample so the first point in range has a delta
	rows, err := s.Store.QueryStats(r.Context(), c.ID, port, from.Add(-time.Duration(s.Cfg.Stats.ReportIntervalSecs)*2*time.Second), to)
	if err != nil {
		return err
	}
	series := reports.Rates(rows)
	for i := range series {
		kept := series[i].Points[:0]
		for _, p := range series[i].Points {
			if !p.TS.Before(from) {
				kept = append(kept, p)
			}
		}
		series[i].Points = kept
	}
	if series == nil {
		series = []reports.Series{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"series": series})
	return nil
}

// SamplesRequest parses samples query parameters; shared with the REST API.
func SamplesRequest(r *http.Request) (policy.Request, error) {
	req := policy.Request{Cmd: "samples"}
	var err error
	if req.Args.Port, err = queryInt(r, "port", 0); err != nil {
		return req, err
	}
	if req.Args.Limit, err = queryInt(r, "limit", 0); err != nil {
		return req, err
	}
	if req.Args.Offset, err = queryInt(r, "offset", 0); err != nil {
		return req, err
	}
	req.Args.Sort = r.URL.Query().Get("sort")
	switch {
	case req.Args.Port < 0 || req.Args.Port > 65535:
		return req, badRequest("端口必须在 1-65535")
	case req.Args.Limit < 0 || req.Args.Limit > 5000:
		return req, badRequest("limit 必须在 1-5000")
	case req.Args.Offset < 0:
		return req, badRequest("offset 不能为负数")
	case req.Args.Sort != "" && req.Args.Sort != "count" && req.Args.Sort != "last_seen":
		return req, badRequest("sort 只能是 count 或 last_seen")
	}
	return req, nil
}

func (s *Server) clientSamples(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	req, err := SamplesRequest(r)
	if err != nil {
		return err
	}
	out, err := s.Hub.Do(r.Context(), c.ID, rc.User.Itcode, req)
	if err != nil {
		return hubErr(err)
	}
	writeJSON(w, http.StatusOK, rawOrNull(out.Result.Result))
	return nil
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	q := r.URL.Query()
	f := store.AuditFilter{ClientID: q.Get("client_id"), Actor: q.Get("actor"), Action: q.Get("action")}
	var err error
	if f.From, err = queryTime(r, "from"); err != nil {
		return err
	}
	if f.To, err = queryTime(r, "to"); err != nil {
		return err
	}
	if f.Limit, err = queryInt(r, "limit", 50); err != nil {
		return err
	}
	if f.Offset, err = queryInt(r, "offset", 0); err != nil {
		return err
	}
	items, total, err := s.Audit.Query(r.Context(), f)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": items})
	return nil
}
