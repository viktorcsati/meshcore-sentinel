package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/app"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
)

const version = "0.1.0"

func main() {
	cfgPath := flag.String("config", "", "Path to JSON config file")
	dryRun := flag.Bool("dry-run", false, "Force observe_only=true (zero RF transmit)")
	checkCfg := flag.Bool("check-config", false, "Validate config and exit")
	showVer := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVer {
		fmt.Println("meshcore-sentinel", version)
		return
	}

	cfg := config.Default()
	if *cfgPath != "" {
		loaded, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "config error: %v\n", err)
			os.Exit(1)
		}
		cfg = loaded
	}
	if *dryRun {
		cfg.ObserveOnly = true
	}
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "invalid config: %v\n", err)
		os.Exit(1)
	}
	if *checkCfg {
		fmt.Printf("config OK (bot=%s mode=%s observe_only=%v capture=%s)\n",
			cfg.BotName, cfg.Bridge.Mode, cfg.ObserveOnly, cfg.CaptureMode)
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	runner, err := app.NewRunner(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "runner error: %v\n", err)
		os.Exit(1)
	}
	if *cfgPath != "" {
		runner.SetConfigPath(*cfgPath)
	}
	if *dryRun {
		runner.SetDryRun(true)
	}

	var apiSrv *api.Server
	if cfg.API.Enabled {
		apiSrv = api.NewServer(runner.StatusProvider(), cfg.API.BearerToken)
		go func() {
			if err := apiSrv.Start(cfg.API.Listen); err != nil {
				fmt.Fprintf(os.Stderr, "API server error: %v\n", err)
			}
		}()
	}

	fmt.Printf("meshcore-sentinel %s starting (bot=%s mode=%s observe_only=%v capture=%s api=%s)\n",
		version, cfg.BotName, cfg.Bridge.Mode, cfg.ObserveOnly, cfg.CaptureMode, cfg.API.Listen)

	if err := runner.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "runner error: %v\n", err)
	}

	if apiSrv != nil {
		apiSrv.Shutdown(context.Background())
	}

	fmt.Println("meshcore-sentinel stopped")
}
