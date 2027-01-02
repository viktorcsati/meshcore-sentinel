package app

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/correlator"
	"github.com/viktorcsati/meshcore-sentinel/internal/geo"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/repeater"
	"github.com/viktorcsati/meshcore-sentinel/internal/responder"
	"github.com/viktorcsati/meshcore-sentinel/internal/safety"
	"github.com/viktorcsati/meshcore-sentinel/internal/storage"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

// Runner is the central orchestrator wiring transport, safety gate, responder registry,
// correlator, and collector into a single interruptible event loop.
type Runner struct {
	cfg               config.Config
	configPath        string
	transport         transport.Transport
	transportFactory  func() (transport.Transport, error)
	gate              *safety.Gate
	registry          *responder.Registry
	pingHandler       *responder.PingHandler
	correlator        *correlator.Correlator
	collector         *storage.Collector
	deduper           *messageDeduper
	atlas             *geo.Atlas
	repeaterStore     *repeater.Store
	repeaterLastPoll  map[string]time.Time
	dryRun            bool
	sleepFunc         func(time.Duration)
	backoffWait       func(ctx context.Context, d time.Duration) bool
	nowFunc           func() time.Time
	mu                sync.RWMutex
	selfInfoReceived  bool
	liveBotName       string
	lastStatus        string
	lastConnectAt     time.Time
	channels          []protocol.ChannelInfo
	autoReconnect     bool
	reconnectAttempts int
	reconnectNotify   chan struct{}
}

// SetConfigPath sets the config.json file path used for persistent live settings saves.
func (r *Runner) SetConfigPath(path string) {
	r.mu.Lock()
	r.configPath = path
	r.mu.Unlock()
}

// buildBridgeArgs constructs CLI arguments for meshcore_bridge.py from cfg.Bridge.
func buildBridgeArgs(b config.BridgeConfig) []string {
	args := []string{b.Script}
	switch strings.ToLower(strings.TrimSpace(b.Mode)) {
	case "serial":
		if p := strings.TrimSpace(b.SerialPort); p != "" {
			args = append(args, "--serial", p)
		}
		if b.BaudRate > 0 {
			args = append(args, "--baud", strconv.Itoa(b.BaudRate))
		}
	case "ble":
		if addr := strings.TrimSpace(b.BLEAddress); addr != "" {
			args = append(args, "--ble", addr)
		}
	case "tcp":
		if addr := strings.TrimSpace(b.TCPAddress); addr != "" {
			args = append(args, "--tcp", addr)
		}
	}
	return args
}

// buildRunner wires all components from cfg and returns a ready Runner.
func buildRunner(cfg config.Config) (*Runner, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	var tr transport.Transport
	var trFactory func() (transport.Transport, error)
	switch cfg.Bridge.Mode {
	case "mock":
		tr = transport.NewMockTransport(64)
	default:
		args := buildBridgeArgs(cfg.Bridge)
		cmd := cfg.Bridge.Command
		trFactory = func() (transport.Transport, error) {
			return transport.NewSubprocessTransport(cmd, args, func(line string) {
				fmt.Fprintf(os.Stderr, "[bridge] %s\n", line)
			})
		}
	}

	gate := safety.NewGate(cfg, time.Now)
	corr := correlator.NewCorrelator(correlator.Config{})
	col := storage.NewCollector(cfg.Storage, cfg.CaptureMode, cfg.LogRXRaw, cfg.LogAdverts, cfg.LogOtherChannels)
	col.SetAllowedChannels(cfg.AllowedChannels)

	reg := responder.NewRegistry()
	pingCfg := responder.DefaultPingConfig()
	pingCfg.Triggers = cfg.Safety.Triggers
	pingCfg.ReplyTemplate = cfg.Safety.ReplyTemplate
	pingCfg.MaxTriggerLen = cfg.Safety.MaxTriggerLen
	pingCfg.MaxReplyBytes = cfg.Safety.MaxReplyBytes
	pingCfg.MaxSenderLen = cfg.Safety.MaxSenderLen
	pingH := responder.NewPingHandler(pingCfg)
	reg.Register(pingH)

	return &Runner{
		cfg:              cfg,
		transport:        tr,
		transportFactory: trFactory,
		gate:             gate,
		registry:         reg,
		pingHandler:      pingH,
		correlator:       corr,
		collector:        col,
		deduper:          newMessageDeduper(cfg.Storage.DataDir),
		atlas:            geo.NewAtlas(cfg.Storage.DataDir, cfg.Bridge.Mode != "mock"),
		repeaterStore:    repeater.NewStore(cfg.Storage.DataDir),
		repeaterLastPoll: make(map[string]time.Time),
		autoReconnect:    cfg.Bridge.AutoReconnect,
		reconnectNotify:  make(chan struct{}, 1),
		nowFunc:          time.Now,
		sleepFunc: func(d time.Duration) {
			time.Sleep(d)
		},
	}, nil
}

func (r *Runner) now() time.Time {
	if r.nowFunc != nil {
		return r.nowFunc()
	}
	return time.Now()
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

// shutdown flushes the collector and closes any active transport.
func (r *Runner) shutdown(ctx context.Context) error {
	if r.atlas != nil {
		r.atlas.Close()
	}
	r.collector.Flush()
	r.collector.Close()
	if tr := r.currentTransport(); tr != nil {
		return tr.Close()
	}
	return nil
}

// recordEvent adds a RecordedEvent to the collector.
func (r *Runner) recordEvent(ev protocol.RecordedEvent) {
	r.collector.AddEvent(ev)
}
