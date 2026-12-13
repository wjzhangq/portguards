package web

import "net/http"

func (s *Server) procFind(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		Names []string `json:"names"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	report, err := s.Hub.FindProcsAll(r.Context(), rc.User.Itcode, in.Names)
	if err != nil {
		return hubErr(err)
	}
	s.audit(r, rc, "", "proc_find", map[string]any{"names": report.Names, "machines": len(report.Machines)}, nil)
	writeJSON(w, http.StatusOK, report)
	return nil
}
