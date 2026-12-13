package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/auth"
	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/httpapi/web"
	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/realip"
	"github.com/wjzhangq/portguards/internal/reports"
	"github.com/wjzhangq/portguards/internal/selfservice"
	"github.com/wjzhangq/portguards/internal/store"
	"github.com/wjzhangq/portguards/internal/version"
	"github.com/wjzhangq/portguards/internal/webui"
)

func setupLogging(level string) {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		l = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: l})))
}

func run(cfg *config.Config) error {
	setupLogging(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(cfg.Database)
	if err != nil {
		return err
	}
	defer st.Close()
	rip, err := realip.New(cfg.TrustedProxies)
	if err != nil {
		return err
	}
	al := audit.New(st)
	authSvc := auth.NewService(cfg.Auth, st, al)
	if err := authSvc.EnsureInitialAdmin(ctx); err != nil {
		return err
	}
	go authSvc.RunSweeper(ctx)

	hubOpts := hub.DefaultOptions(cfg.Stats.ReportIntervalSecs)
	hubOpts.RealIP = rip.ClientIP
	hubOpts.IsHTTPS = rip.IsHTTPS
	h := hub.New(st, al, hubOpts)
	defer h.Shutdown()
	self := selfservice.New(cfg.SelfService, st, h, al)
	h.OnPolicyChanged = self.OnPolicyChanged
	go self.Run(ctx)
	rep := reports.New(st, al)
	rep.OnRuleHits = self.OnRuleHits
	h.OnReport = rep.Hook
	go rep.RunPurger(ctx, cfg.Stats.Retention.D(), cfg.SSHAudit.Retention.D(),
		cfg.AccessEvents.Retention.D(), cfg.EgressEvents.Retention.D())

	mux := http.NewServeMux()
	mux.Handle("/ws", h)
	ws := web.New(&web.Deps{Cfg: cfg, Store: st, Audit: al, Auth: authSvc, RealIP: rip, Hub: h,
		Self: self, OnUserDeleted: self.RevokeUser})
	mux.Handle("/api/web/", ws.Handler())
	mux.Handle("/api/v1/", ws.APIHandler())
	mux.Handle("/download/", ws.Handler())
	mux.Handle("/", webui.Handler())
	go h.RunUpgradeSweeper(ctx)

	srv := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", cfg.Listen, "version", version.Version)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
