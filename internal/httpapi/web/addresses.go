package web

import (
	"net/http"
)

func (s *Server) selfAddresses(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	list, err := s.Self.Addresses(r.Context(), rc.User.Itcode, rc.IP)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, list)
	return nil
}

func (s *Server) selfAddAddress(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		TargetType  string `json:"target_type"`
		TargetValue string `json:"target_value"`
		Label       string `json:"label"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	a, err := s.Self.AddAddress(r.Context(), rc.User.Itcode, in.TargetType, in.TargetValue, in.Label)
	if err != nil {
		return selfErr(err)
	}
	writeJSON(w, http.StatusOK, a)
	return nil
}

func (s *Server) selfUpdateAddress(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Label string `json:"label"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.Self.UpdateAddress(r.Context(), rc.User.Itcode, id, in.Label); err != nil {
		return selfErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}

func (s *Server) selfDeleteAddress(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Self.DeleteAddress(r.Context(), rc.User.Itcode, id); err != nil {
		return selfErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}
