package app

import (
	"path/filepath"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/storage"
)

// StatusProvider implements api.StatusProvider for the Runner.
type statusProvider struct {
	cfg       config.Config
	collector *storage.Collector
}

func (p *statusProvider) Health() map[string]interface{} {
	return map[string]interface{}{
		"bot_name": p.cfg.BotName,
		"mode":     p.cfg.Bridge.Mode,
	}
}

func (p *statusProvider) StorageStats() map[string]interface{} {
	if p.collector != nil {
		return p.collector.Stats()
	}
	return nil
}

func (p *statusProvider) SummariesDir() string {
	return filepath.Join(p.cfg.Storage.DataDir, "summaries")
}

func (p *statusProvider) EventsDir() string {
	return filepath.Join(p.cfg.Storage.DataDir, "events")
}

// StatusProvider returns an api.StatusProvider for this runner.
func (r *Runner) StatusProvider() api.StatusProvider {
	return &statusProvider{cfg: r.cfg, collector: r.collector}
}
