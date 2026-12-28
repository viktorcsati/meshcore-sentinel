package app

import (
	"context"
	"math/rand"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/correlator"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/responder"
	"github.com/viktorcsati/meshcore-sentinel/internal/safety"
	"github.com/viktorcsati/meshcore-sentinel/internal/storage"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

// Runner is the central orchestrator wiring transport, safety gate, responder registry,
// correlator, and collector into a single interruptible event loop.
type Runner struct {
	cfg              config.Config
	transport        transport.Transport
	gate             *safety.Gate
	registry         *responder.Registry
	correlator       *correlator.Correlator
	collector        *storage.Collector
	sleepFunc        func(time.Duration)
	selfInfoReceived bool
}

// buildRunner wires all components from cfg and returns a ready Runner.
func buildRunner(cfg config.Config) (*Runner, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	var tr transport.Transport
	switch cfg.Bridge.Mode {
	case "mock":
		tr = transport.NewMockTransport(64)
	default:
		var err error
		tr, err = transport.NewSubprocessTransport(cfg.Bridge.Command, []string{cfg.Bridge.Script}, nil)
		if err != nil {
			return nil, err
		}
	}

	gate := safety.NewGate(cfg, time.Now)
	corr := correlator.NewCorrelator(correlator.Config{})
	col := storage.NewCollector(cfg.Storage, cfg.CaptureMode, cfg.LogRXRaw, cfg.LogAdverts, cfg.LogOtherChannels)
	col.SetAllowedChannels(cfg.AllowedChannels)

	reg := responder.NewRegistry()
	pingCfg := responder.DefaultPingConfig()
	pingCfg.Triggers = cfg.Safety.Triggers
	pingCfg.MaxTriggerLen = cfg.Safety.MaxTriggerLen
	pingCfg.MaxReplyBytes = cfg.Safety.MaxReplyBytes
	pingCfg.MaxSenderLen = cfg.Safety.MaxSenderLen
	reg.Register(responder.NewPingHandler(pingCfg))

	return &Runner{
		cfg:        cfg,
		transport:  tr,
		gate:       gate,
		registry:   reg,
		correlator: corr,
		collector:  col,
		sleepFunc: func(d time.Duration) {
			time.Sleep(d)
		},
	}, nil
}

// jitter returns a random duration between JitterMinMs and JitterMaxMs.
func (r *Runner) jitter() time.Duration {
	min := r.cfg.Safety.JitterMinMs
	max := r.cfg.Safety.JitterMaxMs
	if min <= 0 || max < min {
		return 0
	}
	return time.Duration(min+rand.Intn(max-min+1)) * time.Millisecond
}

// shutdown flushes the collector and closes the transport.
func (r *Runner) shutdown(ctx context.Context) error {
	r.collector.Flush()
	r.collector.Close()
	return r.transport.Close()
}

// recordEvent adds a RecordedEvent to the collector.
func (r *Runner) recordEvent(ev protocol.RecordedEvent) {
	r.collector.AddEvent(ev)
}
