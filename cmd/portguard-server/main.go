// Command portguard-server runs the portguard management server.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/wjzhangq/portguards/internal/config"
	"github.com/wjzhangq/portguards/internal/version"
)

func main() {
	cfgPath := flag.String("c", "config.yaml", "path to config file")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Printf("portguard-server %s (%s)\n", version.Version, version.Commit)
		return
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config:", err)
		os.Exit(1)
	}
	if err := run(cfg); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config) error {
	slog.Info("starting", "version", version.Version, "listen", cfg.Listen)
	return nil
}
