package auth

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/store"
)

var (
	ErrBadItcode  = errors.New("invalid itcode")
	ErrSendFailed = errors.New("failed to send verification code")
)

type mailer interface {
	Send(ctx context.Context, email, code string) error
}

// Service handles login and session lookup.
type Service struct {
	cfg      config.Auth
	st       *store.Store
	audit    *audit.Logger
	Codes    *Codes
	Sessions *Sessions
	mail     mailer
	now      func() time.Time
}

func NewService(cfg config.Auth, st *store.Store, al *audit.Logger) *Service {
	return &Service{
		cfg: cfg, st: st, audit: al, now: time.Now,
		Codes: NewCodes(CodeOpts{Length: cfg.CodeLength, TTL: cfg.CodeTTL.D(), Resend: cfg.CodeResendInterval.D(),
			MaxAttempts: cfg.CodeMaxAttempts, IPLimit: 10, IPWindow: 10 * time.Minute}),
		Sessions: NewSessions(cfg.SessionTTL.D()),
		mail:     NewSender(cfg.SendCodeURL, cfg.CodeTTL.D(), 10*time.Second),
	}
}

// EnsureInitialAdmin guarantees auth.admin_itcode exists and is an admin.
func (s *Service) EnsureInitialAdmin(ctx context.Context) error {
	return s.st.EnsureAdmin(ctx, s.cfg.AdminItcode)
}

func (s *Service) IsInitialAdmin(itcode string) bool { return itcode == s.cfg.AdminItcode }

func (s *Service) RequestCode(ctx context.Context, itcode, ip string) error {
	if !config.ItcodeRe.MatchString(itcode) {
		return ErrBadItcode
	}
	code, err := s.Codes.Issue(itcode, ip, s.now())
	if err != nil {
		return err
	}
	if err := s.mail.Send(ctx, itcode+"@"+s.cfg.EmailDomain, code); err != nil {
		s.Codes.Cancel(itcode)
		slog.Warn("send code failed", "itcode", itcode, "err", err)
		return ErrSendFailed
	}
	return nil
}

// Login verifies the code, creates the user on first login and opens a session.
func (s *Service) Login(ctx context.Context, itcode, code, ip string) (Session, error) {
	if !config.ItcodeRe.MatchString(itcode) {
		return Session{}, ErrBadItcode
	}
	now := s.now()
	if err := s.Codes.Verify(itcode, strings.TrimSpace(code), now); err != nil {
		s.audit.Log(ctx, audit.Entry{Actor: itcode, Action: "login", Detail: map[string]string{"ip": ip}, OK: false})
		return Session{}, err
	}
	if err := s.st.EnsureUser(ctx, itcode); err != nil {
		return Session{}, err
	}
	if err := s.st.TouchLogin(ctx, itcode, now, ip); err != nil {
		return Session{}, err
	}
	s.audit.Log(ctx, audit.Entry{Actor: itcode, Action: "login", Detail: map[string]string{"ip": ip}, OK: true})
	return s.Sessions.Create(itcode, now), nil
}

// RunSweeper periodically drops expired codes and sessions until ctx ends.
func (s *Service) RunSweeper(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			now := s.now()
			s.Codes.Sweep(now)
			s.Sessions.Sweep(now)
		}
	}
}
