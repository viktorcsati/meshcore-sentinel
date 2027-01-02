package app

import (
	"path/filepath"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/repeater"
	"github.com/viktorcsati/meshcore-sentinel/internal/storage"
)

// StatusProvider implements api.StatusProvider and optional control/live interfaces for the Runner.
type statusProvider struct {
	runner    *Runner
	cfg       config.Config
	collector *storage.Collector
}

type runnerSnapshot struct {
	connected     bool
	botName       string
	observeOnly   bool
	captureMode   string
	autoReconnect bool
	attempts      int
	channelsCount int
	nodesCount    int
}

func (r *Runner) statusSnapshot() runnerSnapshot {
	r.mu.RLock()
	selfOK := r.selfInfoReceived
	botName := r.liveBotName
	if botName == "" {
		botName = r.cfg.BotName
	}
	observeOnly := r.cfg.ObserveOnly
	captureMode := r.cfg.CaptureMode
	autoReconnect := r.autoReconnect
	attempts := r.reconnectAttempts
	channelsCount := len(r.channels)
	tr := r.transport
	r.mu.RUnlock()

	nodesCount := 0
	if r.atlas != nil {
		nodesCount = len(r.atlas.SnapshotNodes())
	}
	trOK := tr != nil && tr.Connected()
	return runnerSnapshot{
		connected:     selfOK && trOK,
		botName:       botName,
		observeOnly:   observeOnly,
		captureMode:   captureMode,
		autoReconnect: autoReconnect,
		attempts:      attempts,
		channelsCount: channelsCount,
		nodesCount:    nodesCount,
	}
}

func (p *statusProvider) Health() map[string]interface{} {
	snap := runnerSnapshot{
		botName:       p.cfg.BotName,
		observeOnly:   p.cfg.ObserveOnly,
		captureMode:   p.cfg.CaptureMode,
		autoReconnect: p.cfg.Bridge.AutoReconnect,
	}
	if p.runner != nil {
		snap = p.runner.statusSnapshot()
	}
	return map[string]interface{}{
		"status":             "ok",
		"bot_name":           snap.botName,
		"mode":               p.cfg.Bridge.Mode,
		"observe_only":       snap.observeOnly,
		"capture_mode":       snap.captureMode,
		"radio_connected":    snap.connected,
		"auto_reconnect":     snap.autoReconnect,
		"reconnect_attempts": snap.attempts,
		"channels_count":     snap.channelsCount,
		"nodes_count":        snap.nodesCount,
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

func (p *statusProvider) Channels() []protocol.ChannelInfo {
	if p.runner == nil {
		return nil
	}
	return p.runner.Channels()
}

func (p *statusProvider) Settings() map[string]interface{} {
	if p.runner == nil {
		return map[string]interface{}{}
	}
	return p.runner.Settings()
}

func (p *statusProvider) UpdateSettings(patch map[string]interface{}) (map[string]interface{}, error) {
	if p.runner == nil {
		return map[string]interface{}{}, nil
	}
	return p.runner.UpdateSettings(patch)
}

func (p *statusProvider) SendChannelMessage(channelIdx int, text string) error {
	if p.runner == nil {
		return api.ErrRadioDisconnected
	}
	return p.runner.SendChannelMessage(channelIdx, text)
}

func (p *statusProvider) Nodes() interface{} {
	if p.runner == nil || p.runner.atlas == nil {
		return []interface{}{}
	}
	return p.runner.atlas.SnapshotNodes()
}

func (p *statusProvider) Repeaters() []repeater.Overview {
	if p.runner == nil {
		return []repeater.Overview{}
	}
	return p.runner.RepeatersOverview()
}

func (p *statusProvider) RepeaterHistory(id string, hours int) (repeater.Overview, []repeater.Sample, error) {
	if p.runner == nil {
		return repeater.Overview{}, nil, api.ErrRadioDisconnected
	}
	return p.runner.RepeaterHistory(id, hours)
}

func (p *statusProvider) PollRepeater(id string) error {
	if p.runner == nil {
		return api.ErrRadioDisconnected
	}
	return p.runner.PollRepeater(id)
}

func (p *statusProvider) UpsertRepeater(rc config.RepeaterConfig) (repeater.Overview, error) {
	if p.runner == nil {
		return repeater.Overview{}, api.ErrRadioDisconnected
	}
	return p.runner.UpsertRepeater(rc)
}

func (p *statusProvider) DeleteRepeater(id string) error {
	if p.runner == nil {
		return api.ErrRadioDisconnected
	}
	return p.runner.DeleteRepeater(id)
}

// StatusProvider returns an api.StatusProvider for this runner.
func (r *Runner) StatusProvider() api.StatusProvider {
	return &statusProvider{runner: r, cfg: r.cfg, collector: r.collector}
}
