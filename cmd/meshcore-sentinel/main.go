package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
)

const version = "0.1.0-scaffold"

func main() {
	cfgPath := flag.String("config", "config.json", "Path to JSON config file")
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
		if _, err := os.Stat(*cfgPath); err == nil {
			loaded, err := config.Load(*cfgPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "config error: %v\n", err)
				os.Exit(1)
			}
			cfg = loaded
		} else if *checkCfg {
			fmt.Fprintf(os.Stderr, "config not found: %s\n", *cfgPath)
			os.Exit(1)
		}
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

	fmt.Printf("meshcore-sentinel %s starting (bot=%s mode=%s observe_only=%v capture=%s api=%s)\n",
		version, cfg.BotName, cfg.Bridge.Mode, cfg.ObserveOnly, cfg.CaptureMode, cfg.API.Listen)
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	fmt.Printf("meshcore-sentinel stopping on %s\n", sig)
}
