package app

import (
	"path/filepath"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/storage"
)

// StatusProvider implements api.StatusProvider for the Runner.
type statusProvider struct {
	runner    *Runner
	cfg       config.Config
	collector *storage.Collector
}

func (r *Runner) statusSnapshot() (connected bool, botName string) {
	r.mu.RLock()
	selfOK := r.selfInfoReceived
	botName = r.liveBotName
	r.mu.RUnlock()
	if botName == "" {
		botName = r.cfg.BotName
	}
	trOK := r.transport != nil && r.transport.Connected()
	return selfOK && trOK, botName
}

func (p *statusProvider) Health() map[string]interface{} {
	connected := false
	botName := p.cfg.BotName
	if p.runner != nil {
		connected, botName = p.runner.statusSnapshot()
	}
	return map[string]interface{}{
		"status":          "ok",
		"bot_name":        botName,
		"mode":            p.cfg.Bridge.Mode,
		"observe_only":    p.cfg.ObserveOnly,
		"capture_mode":    p.cfg.CaptureMode,
		"radio_connected": connected,
	}
}

func (p *statusProvider) StorageStats() map[string]interface{} {
	if p.collector == nil {
		return nil
	}
	stats := p.collector.Stats()
	if _, ok := stats["event_count"]; !ok {
		if cnt, ok := stats["buffered_count"]; ok {
			stats["event_count"] = cnt
		}
	}
	if _, ok := stats["total_bytes"]; !ok {
		var total int64
		if db, ok := stats["disk_bytes"].(int64); ok {
			total += db
		}
		if bb, ok := stats["buffered_bytes"].(int64); ok {
			total += bb
		}
		stats["total_bytes"] = total
	}
	return stats
}

func (p *statusProvider) SummariesDir() string {
	return filepath.Join(p.cfg.Storage.DataDir, "summaries")
}

func (p *statusProvider) EventsDir() string {
	return filepath.Join(p.cfg.Storage.DataDir, "events")
}

// StatusProvider returns an api.StatusProvider for this runner.
func (r *Runner) StatusProvider() api.StatusProvider {
	return &statusProvider{runner: r, cfg: r.cfg, collector: r.collector}
}
