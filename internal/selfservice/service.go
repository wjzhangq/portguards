package selfservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

// Error is a user-facing failure; Message is shown in the UI as is.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Error codes.
const (
	CodeNotFound   = "not_found"
	CodeOffline    = "offline"
	CodeCovered    = "already_covered"
	CodeNotAllowed = "not_allowed"
	CodeRejected   = "rejected" // the client refused the rule
	CodeConflict   = "conflict"
	CodeInvalid    = "invalid_argument"
)

func fail(code, format string, a ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// CommentPrefix marks self-service rules on the client.
const CommentPrefix = "self-service:"

type Service struct {
	cfg  config.SelfService
	st   *store.Store
	h    *hub.Hub
	al   *audit.Logger
	Macs *MacTable
	now  func() time.Time
}

func New(cfg config.SelfService, st *store.Store, h *hub.Hub, al *audit.Logger) *Service {
	return &Service{cfg: cfg, st: st, h: h, al: al, Macs: NewMacTable(cfg.MacLookupMaxAge.D()), now: time.Now}
}

// SetClock overrides the time source (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// MAC returns the MAC last seen for ip, or "".
func (s *Service) MAC(ip string) string {
	mac, _ := s.Macs.Lookup(ip, s.now())
	return mac
}

// HasCap reports whether a client advertised capability name in hello.
func HasCap(raw json.RawMessage, name string) bool {
	var caps map[string]any
	if json.Unmarshal(raw, &caps) != nil {
		return false
	}
	v, _ := caps[name].(bool)
	return v
}

// ServerName is the display name of a client: remark, then hostname.
func ServerName(c *store.Client) string {
	if c.Remark != "" {
		return c.Remark
	}
	return c.Hostname
}

// eligible loads a client that is open for self-service and online.
func (s *Service) eligible(ctx context.Context, clientID string) (*store.Client, error) {
	c, err := s.st.ClientByID(ctx, clientID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !c.SelfService) {
		return nil, fail(CodeNotFound, "服务器不存在或未开放自助申请")
	}
	if err != nil {
		return nil, err
	}
	if live := s.h.LiveState(clientID); live == nil || !live.Ready {
		return nil, fail(CodeOffline, "服务器已离线，请稍后再试")
	}
	return c, nil
}

// Server is an entry in the self-service server list.
type Server struct {
	ClientID string `json:"client_id"`
	ClientIP string `json:"client_ip"`
	Name     string `json:"name"`
}

// Servers lists online clients that allow self-service.
func (s *Service) Servers(ctx context.Context) ([]Server, error) {
	out := []Server{}
	for _, id := range s.h.OnlineIDs() {
		c, err := s.st.ClientByID(ctx, id)
		if err != nil || !c.SelfService {
			continue
		}
		if live := s.h.LiveState(id); live == nil || !live.Ready {
			continue
		}
		out = append(out, Server{ClientID: c.ID, ClientIP: c.ClientIP, Name: ServerName(c)})
	}
	sortServers(out)
	return out, nil
}

// DenyPort is a port a user may request access to.
type DenyPort struct {
	Port    int  `json:"port"`
	MacOnly bool `json:"mac_only"`
}

// Ports lists the deny-mode ports of an eligible client. The live
// ports_report is preferred (it includes listening, unconfigured ports
// under a deny default); the stored policy is the fallback.
func (s *Service) Ports(ctx context.Context, clientID string) ([]DenyPort, error) {
	c, err := s.eligible(ctx, clientID)
	if err != nil {
		return nil, err
	}
	return s.denyPorts(c)
}

func (s *Service) denyPorts(c *store.Client) ([]DenyPort, error) {
	p, err := policy.Parse(c.Policy)
	if err != nil {
		return nil, err
	}
	out := []DenyPort{}
	seen := map[int]bool{}
	if live := s.h.LiveState(c.ID); live != nil && len(live.Ports) > 0 {
		var rep struct {
			Ports []struct {
				Port      int         `json:"port"`
				Mode      policy.Mode `json:"mode"`
				Protected bool        `json:"protected"`
				MacOnly   bool        `json:"mac_only"`
			} `json:"ports"`
		}
		if json.Unmarshal(live.Ports, &rep) == nil {
			for _, r := range rep.Ports {
				if r.Mode == policy.Deny && !r.Protected && !seen[r.Port] {
					seen[r.Port] = true
					out = append(out, DenyPort{Port: r.Port, MacOnly: r.MacOnly})
				}
			}
		}
	}
	protected := hub.ClientCtx(c).Protected
	for _, pp := range p.Ports {
		if seen[pp.Port] || p.EffectiveMode(pp.Port) != policy.Deny || contains(protected, pp.Port) {
			continue
		}
		seen[pp.Port] = true
		out = append(out, DenyPort{Port: pp.Port, MacOnly: pp.MacOnly})
	}
	sortPorts(out)
	return out, nil
}

// ApplyRequest is a user's request. AddressID picks an address-book entry;
// otherwise UseMAC selects the requester's MAC instead of the request IP.
type ApplyRequest struct {
	Itcode    string
	IP        string
	ClientID  string
	Port      int
	UseMAC    bool
	AddressID int64
}

// Apply adds the user's IP or MAC to the whitelist of a deny port.
func (s *Service) Apply(ctx context.Context, in ApplyRequest) (*store.Application, error) {
	c, err := s.eligible(ctx, in.ClientID)
	if err != nil {
		return nil, err
	}
	ports, err := s.denyPorts(c)
	if err != nil {
		return nil, err
	}
	idx := -1
	for i, p := range ports {
		if p.Port == in.Port {
			idx = i
		}
	}
	if idx < 0 {
		return nil, fail(CodeNotAllowed, "端口 %d 当前不是 deny 模式，无需申请", in.Port)
	}
	target, err := s.resolveTarget(ctx, in, ports[idx].MacOnly)
	if err != nil {
		return nil, err
	}
	if err := coverage(c, in.Port, target); err != nil {
		return nil, err
	}
	req, err := listReq("list_add", in.Port, target, CommentPrefix+in.Itcode)
	if err != nil {
		return nil, err
	}
	if _, err := s.h.DoLive(ctx, c.ID, in.Itcode, req); err != nil {
		return nil, userErr(err)
	}
	now := s.now()
	app := &store.Application{Itcode: in.Itcode, ClientID: c.ID, Port: in.Port, TargetType: targetType(target),
		TargetValue: targetValue(target), CreatedAt: now, ExpiresAt: now.Add(s.cfg.RenewPeriod.D())}
	if err := s.st.CreateApplication(ctx, app); err != nil {
		return nil, err
	}
	s.al.Log(ctx, audit.Entry{Actor: in.Itcode, ClientID: c.ID, Action: "self_service_apply", OK: true,
		Detail: map[string]any{"port": in.Port, "target": target, "application_id": app.ID,
			"address_id": in.AddressID}})
	return app, nil
}

// resolveTarget picks the address to whitelist: an address-book entry, the
// requester's MAC, or the request IP.
func (s *Service) resolveTarget(ctx context.Context, in ApplyRequest, macOnly bool) (policy.Target, error) {
	var target policy.Target
	switch {
	case in.AddressID != 0:
		a, err := s.st.AddressByID(ctx, in.Itcode, in.AddressID)
		if err != nil {
			return target, addrErr(err)
		}
		if a.TargetType != "mac" && macOnly {
			return target, fail(CodeNotAllowed, "该端口只允许按 MAC 放行，请选择 MAC 地址")
		}
		target = appTarget(&store.Application{TargetType: a.TargetType, TargetValue: a.TargetValue})
	case in.UseMAC || macOnly:
		mac := s.MAC(in.IP)
		if mac == "" {
			if macOnly {
				return target, fail(CodeNotAllowed, "该端口只允许按 MAC 放行，但未查到你的 MAC")
			}
			return target, fail(CodeNotAllowed, "未查到你的 MAC，请改用 IP")
		}
		target.MAC = mac
	default:
		target.IP = in.IP
	}
	out, err := target.Normalize()
	if err != nil {
		return target, fail(CodeNotAllowed, "无法使用地址 %s（仅支持 IPv4）", target.String())
	}
	return out, nil
}

// coverage rejects a target the whitelist already admits; the client would
// refuse the overlapping rule anyway.
func coverage(c *store.Client, port int, t policy.Target) error {
	p, err := policy.Parse(c.Policy)
	if err != nil {
		return err
	}
	pp := p.Port(port)
	if pp == nil {
		return nil
	}
	if t.IP != "" {
		if r, ok := policy.Covers(pp.Whitelist, t.IP); ok {
			return fail(CodeCovered, "你已可以访问，被规则 %s 覆盖", r.Target.String())
		}
		return nil
	}
	if policy.HasMAC(pp.Whitelist, t.MAC) {
		return fail(CodeCovered, "你已可以访问，被规则 %s 覆盖", t.String())
	}
	return nil
}

// userErr turns a hub failure into a message for the applicant.
func userErr(err error) error {
	var pe *policy.Error
	var ce *hub.ErrorObj
	switch {
	case errors.Is(err, hub.ErrOffline):
		return fail(CodeOffline, "服务器已离线，请稍后再试")
	case errors.Is(err, hub.ErrTimeout):
		return fail(CodeOffline, "服务器未及时应答，请稍后再试")
	case errors.As(err, &pe):
		return fail(CodeRejected, "申请失败（%s）：%s", pe.Code, pe.Message)
	case errors.As(err, &ce):
		return fail(CodeRejected, "申请失败（%s）：%s", ce.Code, ce.Message)
	}
	return err
}

func listReq(cmd string, port int, t policy.Target, comment string) (policy.Request, error) {
	args := map[string]any{"port": port, "kind": "whitelist", "keep_established": false}
	if cmd == "list_add" {
		args["target"] = t
		args["comment"] = comment
		args["force"] = false
	} else {
		args["sel"] = map[string]any{"value": t}
	}
	b, err := json.Marshal(map[string]any{"cmd": cmd, "args": args})
	if err != nil {
		return policy.Request{}, err
	}
	return policy.ParseCmd(b)
}

func targetType(t policy.Target) string {
	if t.MAC != "" {
		return "mac"
	}
	return "ip"
}

func targetValue(t policy.Target) string {
	if t.MAC != "" {
		return t.MAC
	}
	return t.IP
}

func appTarget(a *store.Application) policy.Target {
	if a.TargetType == "mac" {
		return policy.Target{MAC: a.TargetValue}
	}
	return policy.Target{IP: a.TargetValue}
}

func contains(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
