package app

import (
	"path/filepath"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/storage"
)

// StatusProvider implements api.StatusProvider and api.ReconnectController for the Runner.
type statusProvider struct {
	runner    *Runner
	cfg       config.Config
	collector *storage.Collector
}

func (r *Runner) statusSnapshot() (connected bool, botName string, autoReconnect bool, attempts int) {
	r.mu.RLock()
	selfOK := r.selfInfoReceived
	botName = r.liveBotName
	autoReconnect = r.autoReconnect
	attempts = r.reconnectAttempts
	tr := r.transport
	r.mu.RUnlock()
	if botName == "" {
		botName = r.cfg.BotName
	}
	trOK := tr != nil && tr.Connected()
	return selfOK && trOK, botName, autoReconnect, attempts
}

func (p *statusProvider) Health() map[string]interface{} {
	connected := false
	botName := p.cfg.BotName
	autoReconnect := p.cfg.Bridge.AutoReconnect
	attempts := 0
	if p.runner != nil {
		connected, botName, autoReconnect, attempts = p.runner.statusSnapshot()
	}
	return map[string]interface{}{
		"status":             "ok",
		"bot_name":           botName,
		"mode":               p.cfg.Bridge.Mode,
		"observe_only":       p.cfg.ObserveOnly,
		"capture_mode":       p.cfg.CaptureMode,
		"radio_connected":    connected,
		"auto_reconnect":     autoReconnect,
		"reconnect_attempts": attempts,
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

func (p *statusProvider) AutoReconnect() bool {
	if p.runner == nil {
		return false
	}
	return p.runner.AutoReconnectEnabled()
}

func (p *statusProvider) SetAutoReconnect(enabled bool) {
	if p.runner != nil {
		p.runner.SetAutoReconnect(enabled)
	}
}

func (p *statusProvider) TriggerReconnect() {
	if p.runner != nil {
		p.runner.TriggerReconnect()
	}
}

func (p *statusProvider) BufferedDates() []string {
	if p.collector == nil {
		return nil
	}
	return p.collector.BufferedDates()
}

func (p *statusProvider) BufferedEventsForDate(date string) []string {
	if p.collector == nil {
		return nil
	}
	return p.collector.BufferedLinesForDate(date)
}

// StatusProvider returns an api.StatusProvider for this runner.
func (r *Runner) StatusProvider() api.StatusProvider {
	return &statusProvider{runner: r, cfg: r.cfg, collector: r.collector}
}
