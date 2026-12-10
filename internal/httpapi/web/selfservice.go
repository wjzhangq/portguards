package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/wjzhangq/portguards/internal/selfservice"
)

// selfErr maps self-service failures to HTTP errors; messages are user-facing.
func selfErr(err error) error {
	var se *selfservice.Error
	if !errors.As(err, &se) {
		return err
	}
	status := map[string]int{
		selfservice.CodeNotFound:   http.StatusNotFound,
		selfservice.CodeOffline:    http.StatusServiceUnavailable,
		selfservice.CodeCovered:    http.StatusConflict,
		selfservice.CodeNotAllowed: http.StatusBadRequest,
		selfservice.CodeRejected:   http.StatusConflict,
		selfservice.CodeConflict:   http.StatusConflict,
		selfservice.CodeInvalid:    http.StatusBadRequest,
	}[se.Code]
	if status == 0 {
		status = http.StatusBadRequest
	}
	return errf(status, se.Code, se.Message)
}

func (s *Server) selfHome(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	h, err := s.Self.Home(r.Context(), rc.User.Itcode, rc.IP)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, h)
	return nil
}

func (s *Server) selfServers(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	list, err := s.Self.Servers(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": list})
	return nil
}

func (s *Server) selfPorts(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	ports, err := s.Self.Ports(r.Context(), r.PathValue("id"))
	if err != nil {
		return selfErr(err)
	}
	out := map[string]any{"ip": rc.IP, "ports": ports}
	if mac := s.Self.MAC(rc.IP); mac != "" {
		out["mac"] = mac
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) selfApply(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	var in struct {
		ClientID  string `json:"client_id"`
		Port      int    `json:"port"`
		UseMAC    bool   `json:"use_mac"`
		AddressID int64  `json:"address_id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.ClientID == "" || in.Port < 1 || in.Port > 65535 {
		return badRequest("请选择服务器和端口")
	}
	app, err := s.Self.Apply(r.Context(), selfservice.ApplyRequest{Itcode: rc.User.Itcode, IP: rc.IP,
		ClientID: in.ClientID, Port: in.Port, UseMAC: in.UseMAC, AddressID: in.AddressID})
	if err != nil {
		return selfErr(err)
	}
	writeJSON(w, http.StatusOK, app)
	return nil
}

func (s *Server) selfRevoke(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return badRequest("路径参数 id 不合法")
	}
	if err := s.Self.Revoke(r.Context(), rc.User.Itcode, id); err != nil {
		return selfErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	return nil
}
