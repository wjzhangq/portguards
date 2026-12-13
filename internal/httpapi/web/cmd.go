package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
)

// hubErr maps hub and policy errors to HTTP errors for the UI.
func hubErr(err error) error {
	var pe *policy.Error
	var ce *hub.ErrorObj
	switch {
	case err == nil:
		return nil
	case errors.As(err, &pe):
		return codeErr(pe.Code, pe.Message)
	case errors.As(err, &ce):
		return codeErr(ce.Code, ce.Message)
	case errors.Is(err, hub.ErrOffline):
		return errf(http.StatusServiceUnavailable, "offline", "客户端离线")
	case errors.Is(err, hub.ErrTimeout):
		return errf(http.StatusGatewayTimeout, "timeout", "客户端未在规定时间内应答，已下发 sync 对齐状态")
	case errors.Is(err, hub.ErrNoPolicy):
		return errf(http.StatusConflict, "no_policy", "客户端尚未上传本地策略")
	case errors.Is(err, hub.ErrUnsupportedCommand):
		return errf(http.StatusConflict, "unsupported_command", "客户端不接受该指令")
	}
	return err
}

func codeErr(code, msg string) error {
	switch code {
	case "need_force":
		return errf(http.StatusConflict, code, msg)
	case "internal":
		return errf(http.StatusBadGateway, code, msg)
	case "revision_mismatch", "not_synced":
		return errf(http.StatusConflict, code, "客户端状态不一致，已下发 sync，请稍后重试（"+msg+"）")
	}
	return errf(http.StatusBadRequest, code, msg)
}

var adminCmds = map[string]bool{"set_mode": true, "set_mac_only": true, "list_add": true, "list_rm": true,
	"sample_enable": true, "sample_disable": true, "sample_rate": true, "sample_clear": true}

func (s *Server) clientCmd(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	var in struct {
		Cmd  string          `json:"cmd"`
		Args json.RawMessage `json:"args"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if !adminCmds[in.Cmd] {
		return badRequest("不支持的指令 " + in.Cmd)
	}
	var args policy.Args
	if len(in.Args) > 0 {
		dec := json.NewDecoder(bytesReader(in.Args))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&args); err != nil {
			return badRequest("指令参数错误: " + err.Error())
		}
	}
	if args.Comment != "" && len(args.Comment) > policy.MaxCommentLen {
		return badRequest("备注不能超过 256 字节")
	}
	out, err := s.Hub.Do(r.Context(), c.ID, rc.User.Itcode, policy.Request{Cmd: in.Cmd, Args: args})
	if err != nil {
		return hubErr(err)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) putPolicy(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.loadClient(r)
	if err != nil {
		return err
	}
	var in struct {
		DefaultMode *policy.Mode   `json:"default_mode"`
		GatewayMACs *[]string      `json:"gateway_macs"`
		Sample      *policy.Sample `json:"sample"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	out, err := s.Hub.UpdatePolicy(r.Context(), c.ID, rc.User.Itcode, func(p *policy.Policy) error {
		if in.DefaultMode != nil {
			p.DefaultMode = *in.DefaultMode
		}
		if in.GatewayMACs != nil {
			p.GatewayMACs = *in.GatewayMACs
		}
		if in.Sample != nil {
			if in.Sample.MaxSourcesPerPort < 0 {
				return policy.Errf(policy.CodeInvalidArgument, "max_sources_per_port must be >= 0")
			}
			p.Sample = in.Sample
		}
		return nil
	})
	if err != nil {
		return hubErr(err)
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// audit records an admin action performed through the web API.
func (s *Server) audit(r *http.Request, rc *reqCtx, clientID, action string, detail any, err error) {
	s.Audit.Log(r.Context(), audit.Entry{Actor: rc.User.Itcode, ClientID: clientID, Action: action, Detail: detail, OK: err == nil})
}
