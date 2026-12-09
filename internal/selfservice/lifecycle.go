package selfservice

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/reports"
	"github.com/wjzhangq/portguards/internal/store"
)

// Access is one granted access on the user's home page.
type Access struct {
	ID           int64      `json:"id"`
	ClientID     string     `json:"client_id"`
	ClientIP     string     `json:"client_ip"`
	ServerName   string     `json:"server_name"`
	Port         int        `json:"port"`
	TargetType   string     `json:"target_type"`
	TargetValue  string     `json:"target_value"`
	CreatedAt    time.Time  `json:"created_at"`
	LastHitAt    *time.Time `json:"last_hit_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	Status       string     `json:"status"` // active | pending | failed
	StatusReason string     `json:"status_reason,omitempty"`
	AutoRenew    bool       `json:"auto_renew"`
}

// Home is the data of the user's home page.
type Home struct {
	IP       string   `json:"ip"`
	MAC      string   `json:"mac,omitempty"`
	Accesses []Access `json:"accesses"`
}

func (s *Service) Home(ctx context.Context, itcode, ip string) (*Home, error) {
	apps, err := s.st.ApplicationsByUser(ctx, itcode)
	if err != nil {
		return nil, err
	}
	out := &Home{IP: ip, MAC: s.MAC(ip), Accesses: []Access{}}
	clients := map[string]*store.Client{}
	for i := range apps {
		a := &apps[i]
		c, ok := clients[a.ClientID]
		if !ok {
			if c, err = s.st.ClientByID(ctx, a.ClientID); err != nil {
				continue
			}
			clients[a.ClientID] = c
		}
		v := Access{ID: a.ID, ClientID: c.ID, ClientIP: c.ClientIP, ServerName: ServerName(c), Port: a.Port,
			TargetType: a.TargetType, TargetValue: a.TargetValue, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt,
			Status: "active", AutoRenew: HasCap(c.Capabilities, "rule_hits")}
		if !a.LastHitAt.IsZero() {
			t := a.LastHitAt
			v.LastHitAt = &t
		}
		switch {
		case c.SyncError != "":
			v.Status, v.StatusReason = "failed", c.SyncError
		case c.Revision != c.AppliedRevision:
			v.Status = "pending"
		}
		out.Accesses = append(out.Accesses, v)
	}
	return out, nil
}

// Revoke removes one of the user's own applications and its rule. While the
// client is offline the stored policy changes and the next sync applies it.
func (s *Service) Revoke(ctx context.Context, itcode string, id int64) error {
	a, err := s.st.ApplicationByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && a.Itcode != itcode) {
		return fail(CodeNotFound, "申请不存在")
	}
	if err != nil {
		return err
	}
	if err := s.remove(ctx, a, itcode); err != nil {
		return userErr(err)
	}
	s.al.Log(ctx, audit.Entry{Actor: itcode, ClientID: a.ClientID, Action: "self_service_revoke", OK: true,
		Detail: map[string]any{"application_id": a.ID, "port": a.Port, "target": appTarget(a)}})
	return nil
}

// remove deletes the rule (if still present) and the record.
func (s *Service) remove(ctx context.Context, a *store.Application, operator string) error {
	req, err := listReq("list_rm", a.Port, appTarget(a), "")
	if err != nil {
		return err
	}
	_, err = s.h.Do(ctx, a.ClientID, operator, req)
	if err != nil && !policy.IsCode(err, policy.CodeNotFound) && !isClientCode(err, policy.CodeNotFound) {
		return err
	}
	if err := s.st.DeleteApplication(ctx, a.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// RevokeUser removes every application of a deleted user.
func (s *Service) RevokeUser(itcode string) {
	ctx := context.Background()
	apps, err := s.st.ApplicationsByUser(ctx, itcode)
	if err != nil {
		slog.Error("list applications failed", "itcode", itcode, "err", err)
		return
	}
	for i := range apps {
		if err := s.remove(ctx, &apps[i], audit.System); err != nil {
			slog.Warn("revoke application failed", "id", apps[i].ID, "err", err)
		}
	}
}

// OnPolicyChanged deletes records whose rule no longer exists, whoever
// removed it (admin, pgctl op, reload). Called with the client lock held,
// so it must not call back into the hub.
func (s *Service) OnPolicyChanged(clientID string, _, after policy.Policy) {
	ctx := context.Background()
	apps, err := s.st.ApplicationsByClient(ctx, clientID)
	if err != nil {
		slog.Error("list applications failed", "client_id", clientID, "err", err)
		return
	}
	for i := range apps {
		a := &apps[i]
		if ruleExists(&after, a) {
			continue
		}
		if err := s.st.DeleteApplication(ctx, a.ID); err != nil {
			continue // already gone
		}
		s.al.Log(ctx, audit.Entry{Actor: audit.System, ClientID: clientID, Action: "self_service_removed", OK: true,
			Detail: map[string]any{"application_id": a.ID, "itcode": a.Itcode, "port": a.Port, "target": appTarget(a)}})
	}
}

func ruleExists(p *policy.Policy, a *store.Application) bool {
	pp := p.Port(a.Port)
	if pp == nil {
		return false
	}
	t := appTarget(a)
	return slices.ContainsFunc(pp.Whitelist, func(r policy.Rule) bool { return r.Target.Equal(t) })
}

// OnRuleHits renews applications that saw traffic: expires = last hit + renew period.
// Renewals are audited at most once a day per application to keep the log readable.
func (s *Service) OnRuleHits(clientID string, hits []reports.RuleHit) {
	ctx := context.Background()
	for _, h := range hits {
		if h.Kind != "whitelist" || h.LastHit.IsZero() {
			continue
		}
		a, err := s.st.ApplicationByTarget(ctx, clientID, h.Port, targetType(h.Target), targetValue(h.Target))
		if err != nil {
			continue // not a self-service rule
		}
		if !h.LastHit.After(a.LastHitAt) {
			continue
		}
		exp := a.ExpiresAt
		if e := h.LastHit.Add(s.cfg.RenewPeriod.D()); e.After(exp) {
			exp = e
		}
		if err := s.st.UpdateApplicationHit(ctx, a.ID, h.LastHit, exp); err != nil {
			slog.Warn("renew application failed", "id", a.ID, "err", err)
			continue
		}
		if a.LastHitAt.IsZero() || h.LastHit.Sub(a.LastHitAt) >= 24*time.Hour {
			s.al.Log(ctx, audit.Entry{Actor: audit.System, ClientID: clientID, Action: "self_service_renew", OK: true,
				Detail: map[string]any{"application_id": a.ID, "itcode": a.Itcode, "expires_at": exp.UTC()}})
		}
	}
}

// ExpireOnce removes expired applications. Clients that cannot report rule
// hits never renew, so their applications are left alone (PRD §5.3).
func (s *Service) ExpireOnce(ctx context.Context) {
	apps, err := s.st.ExpiredApplications(ctx, s.now())
	if err != nil {
		slog.Error("list expired applications failed", "err", err)
		return
	}
	for i := range apps {
		a := &apps[i]
		c, err := s.st.ClientByID(ctx, a.ClientID)
		if err != nil || !HasCap(c.Capabilities, "rule_hits") {
			continue
		}
		err = s.remove(ctx, a, audit.System)
		s.al.Log(ctx, audit.Entry{Actor: audit.System, ClientID: a.ClientID, Action: "self_service_expire", OK: err == nil,
			Detail: map[string]any{"application_id": a.ID, "itcode": a.Itcode, "port": a.Port, "target": appTarget(a),
				"error": errString(err)}})
	}
}

// PollMacsOnce queries samples of every monitor port of online clients.
func (s *Service) PollMacsOnce(ctx context.Context) {
	for _, id := range s.h.OnlineIDs() {
		c, err := s.st.ClientByID(ctx, id)
		if err != nil {
			continue
		}
		p, err := policy.Parse(c.Policy)
		if err != nil {
			continue
		}
		for _, pp := range p.Ports {
			if p.EffectiveMode(pp.Port) == policy.Monitor {
				s.pollPort(ctx, id, pp.Port)
			}
		}
	}
	s.Macs.Sweep(s.now())
}

func (s *Service) pollPort(ctx context.Context, clientID string, port int) {
	req, err := policy.ParseCmd([]byte(`{"cmd":"samples","args":{"port":` + itoa(port) +
		`,"limit":5000,"offset":0,"sort":"last_seen"}}`))
	if err != nil {
		return
	}
	out, err := s.h.Do(ctx, clientID, audit.System, req)
	if err != nil {
		slog.Debug("mac lookup samples failed", "client_id", clientID, "port", port, "err", err)
		return
	}
	var res struct {
		Samples []struct {
			IP       string    `json:"ip"`
			MAC      *string   `json:"mac"`
			LastSeen time.Time `json:"last_seen"`
		} `json:"samples"`
	}
	if json.Unmarshal(out.Result.Result, &res) != nil {
		return
	}
	for _, smp := range res.Samples {
		if smp.MAC != nil {
			s.Macs.Observe(smp.IP, *smp.MAC, smp.LastSeen)
		}
	}
}

// Run starts the expiry and MAC lookup loops until ctx ends.
func (s *Service) Run(ctx context.Context) {
	go every(ctx, s.cfg.MacLookupInterval.D(), s.PollMacsOnce)
	every(ctx, s.cfg.ExpireCheckInterval.D(), s.ExpireOnce)
}

func every(ctx context.Context, d time.Duration, fn func(context.Context)) {
	fn(ctx)
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn(ctx)
		}
	}
}

func isClientCode(err error, code string) bool {
	var ce *hub.ErrorObj
	return errors.As(err, &ce) && ce.Code == code
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func sortServers(s []Server) {
	slices.SortFunc(s, func(a, b Server) int { return strings.Compare(a.ClientIP, b.ClientIP) })
}

func sortPorts(p []DenyPort) {
	slices.SortFunc(p, func(a, b DenyPort) int { return a.Port - b.Port })
}
