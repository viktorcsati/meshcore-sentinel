package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/responder"
)

func cloneConfig(cfg config.Config) config.Config {
	c := cfg
	c.AllowedChannels = append([]string(nil), cfg.AllowedChannels...)
	c.Safety.Triggers = append([]string(nil), cfg.Safety.Triggers...)
	c.Repeaters = append([]config.RepeaterConfig(nil), cfg.Repeaters...)
	return c
}

// Channels returns discovered radio channels sorted by slot, or configured allowlist fallbacks.
func (r *Runner) Channels() []protocol.ChannelInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.channels) > 0 {
		out := make([]protocol.ChannelInfo, len(r.channels))
		copy(out, r.channels)
		return out
	}
	out := make([]protocol.ChannelInfo, 0, len(r.cfg.AllowedChannels))
	for _, ch := range r.cfg.AllowedChannels {
		if name := strings.TrimSpace(ch); name != "" {
			out = append(out, protocol.ChannelInfo{Idx: -1, Name: name})
		}
	}
	return out
}

// Settings returns a snapshot of mutable runtime settings.
func (r *Runner) Settings() map[string]interface{} {
	r.mu.RLock()
	cfg := cloneConfig(r.cfg)
	autoRec := r.autoReconnect
	persisted := r.configPath != ""
	r.mu.RUnlock()

	return map[string]interface{}{
		"observe_only":        cfg.ObserveOnly,
		"allowed_channels":    cfg.AllowedChannels,
		"capture_mode":        cfg.CaptureMode,
		"log_rx_raw":          cfg.LogRXRaw,
		"log_adverts":         cfg.LogAdverts,
		"log_other_channels":  cfg.LogOtherChannels,
		"auto_reconnect":      autoRec,
		"triggers":            cfg.Safety.Triggers,
		"reply_template":      cfg.Safety.ReplyTemplate,
		"max_trigger_len":     cfg.Safety.MaxTriggerLen,
		"max_reply_bytes":     cfg.Safety.MaxReplyBytes,
		"max_sender_len":      cfg.Safety.MaxSenderLen,
		"max_response_hops":   cfg.Safety.MaxResponseHops,
		"jitter_min_ms":       cfg.Safety.JitterMinMs,
		"jitter_max_ms":       cfg.Safety.JitterMaxMs,
		"dedup_window_sec":    cfg.Safety.DedupWindowSec,
		"sender_cooldown_sec": cfg.Safety.SenderCooldownSec,
		"channel_spacing_sec": cfg.Safety.ChannelSpacingSec,
		"max_tx_per_10min":    cfg.Safety.MaxTXPer10Min,
		"max_tx_per_hour":     cfg.Safety.MaxTXPerHour,
		"config_persisted":    persisted,
	}
}

// UpdateSettings validates, optionally persists to config.json, and applies settings live.
func (r *Runner) UpdateSettings(patch map[string]interface{}) (map[string]interface{}, error) {
	r.mu.Lock()
	candidate := cloneConfig(r.cfg)
	if err := applySettingsPatch(&candidate, patch); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if err := candidate.Validate(); err != nil {
		r.mu.Unlock()
		return nil, err
	}
	if r.configPath != "" {
		if err := config.Save(r.configPath, candidate); err != nil {
			r.mu.Unlock()
			return nil, err
		}
	}
	r.cfg = candidate
	r.autoReconnect = candidate.Bridge.AutoReconnect
	notifyCh := r.reconnectNotify
	pingH := r.pingHandler
	r.mu.Unlock()

	r.gate.UpdateConfig(candidate.ObserveOnly, candidate.AllowedChannels, candidate.Safety)
	if pingH != nil {
		pingH.UpdateConfig(responder.PingConfig{
			MaxReplyBytes: candidate.Safety.MaxReplyBytes,
			MaxSenderLen:  candidate.Safety.MaxSenderLen,
			Triggers:      candidate.Safety.Triggers,
			MaxTriggerLen: candidate.Safety.MaxTriggerLen,
			ReplyTemplate: candidate.Safety.ReplyTemplate,
		})
	}
	r.collector.UpdateCaptureSettings(
		candidate.CaptureMode,
		candidate.LogRXRaw,
		candidate.LogAdverts,
		candidate.LogOtherChannels,
		candidate.AllowedChannels,
	)
	if candidate.Bridge.AutoReconnect && notifyCh != nil {
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	}
	return r.Settings(), nil
}

// SendChannelMessage transmits a manual channel message over the active radio link and logs it.
func (r *Runner) SendChannelMessage(channelIdx int, text string) error {
	if channelIdx < 0 || channelIdx > 7 {
		return errors.New("channel_idx must be between 0 and 7")
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return errors.New("message text must not be empty")
	}
	if len(trimmed) > 150 {
		return fmt.Errorf("message text exceeds 150 bytes (%d bytes)", len(trimmed))
	}

	tr := r.currentTransport()
	if tr == nil || !tr.Connected() {
		return fmt.Errorf("cannot send message: %w", api.ErrRadioDisconnected)
	}

	cmd := protocol.OutboundCommand{
		Cmd:        protocol.CmdSendChannelMsg,
		ChannelIdx: channelIdx,
		Text:       trimmed,
	}
	if err := tr.Send(context.Background(), cmd); err != nil {
		return fmt.Errorf("transmit channel message: %w", err)
	}

	r.mu.RLock()
	botName := r.liveBotName
	if botName == "" {
		botName = r.cfg.BotName
	}
	channelName := fmt.Sprintf("ch%d", channelIdx)
	for _, ch := range r.channels {
		if ch.Idx == channelIdx && ch.Name != "" {
			channelName = ch.Name
			break
		}
	}
	r.mu.RUnlock()

	now := time.Now().UTC().Format(time.RFC3339)
	r.recordEvent(protocol.RecordedEvent{
		SchemaVersion: protocol.SchemaVersion,
		RecordedAt:    now,
		Event: protocol.InboundEvent{
			Type:        protocol.EventChannelMsg,
			Timestamp:   now,
			ChannelIdx:  channelIdx,
			ChannelName: channelName,
			Sender:      botName,
			Text:        trimmed,
		},
		Decision: "manual_tx",
	})
	return nil
}

func toBool(v interface{}) (bool, error) {
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("expected boolean, got %T", v)
	}
	return b, nil
}

func toInt(v interface{}) (int, error) {
	switch n := v.(type) {
	case int:
		return n, nil
	case int64:
		return int(n), nil
	case float64:
		return int(n), nil
	default:
		return 0, fmt.Errorf("expected integer, got %T", v)
	}
}

func toStringSlice(v interface{}) ([]string, error) {
	var raw []string
	switch s := v.(type) {
	case []string:
		raw = s
	case []interface{}:
		raw = make([]string, 0, len(s))
		for _, item := range s {
			str, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("expected string element, got %T", item)
			}
			raw = append(raw, str)
		}
	default:
		return nil, fmt.Errorf("expected string array, got %T", v)
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out, nil
}

func applySettingsPatch(cfg *config.Config, patch map[string]interface{}) error {
	for k, v := range patch {
		switch k {
		case "observe_only":
			b, err := toBool(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.ObserveOnly = b
		case "allowed_channels":
			s, err := toStringSlice(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.AllowedChannels = s
		case "capture_mode":
			str, ok := v.(string)
			if !ok {
				return fmt.Errorf("%s: expected string", k)
			}
			cfg.CaptureMode = strings.TrimSpace(str)
		case "log_rx_raw":
			b, err := toBool(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.LogRXRaw = b
		case "log_adverts":
			b, err := toBool(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.LogAdverts = b
		case "log_other_channels":
			b, err := toBool(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.LogOtherChannels = b
		case "auto_reconnect":
			b, err := toBool(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.Bridge.AutoReconnect = b
		case "triggers":
			s, err := toStringSlice(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			if len(s) == 0 {
				return errors.New("triggers must not be empty")
			}
			cfg.Safety.Triggers = s
		case "reply_template":
			str, ok := v.(string)
			if !ok {
				return fmt.Errorf("%s: expected string", k)
			}
			trimmed := strings.TrimSpace(str)
			if trimmed == "" {
				return errors.New("reply_template must not be empty")
			}
			cfg.Safety.ReplyTemplate = trimmed
		case "max_trigger_len":
			n, err := toInt(v)
			if err != nil || n <= 0 {
				return fmt.Errorf("%s: must be positive integer", k)
			}
			cfg.Safety.MaxTriggerLen = n
		case "max_reply_bytes":
			n, err := toInt(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.Safety.MaxReplyBytes = n
		case "max_sender_len":
			n, err := toInt(v)
			if err != nil || n <= 0 {
				return fmt.Errorf("%s: must be positive integer", k)
			}
			cfg.Safety.MaxSenderLen = n
		case "max_response_hops":
			n, err := toInt(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.Safety.MaxResponseHops = n
		case "jitter_min_ms":
			n, err := toInt(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.Safety.JitterMinMs = n
		case "jitter_max_ms":
			n, err := toInt(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.Safety.JitterMaxMs = n
		case "dedup_window_sec":
			n, err := toInt(v)
			if err != nil || n < 0 {
				return fmt.Errorf("%s: must be non-negative integer", k)
			}
			cfg.Safety.DedupWindowSec = n
		case "sender_cooldown_sec":
			n, err := toInt(v)
			if err != nil || n < 0 {
				return fmt.Errorf("%s: must be non-negative integer", k)
			}
			cfg.Safety.SenderCooldownSec = n
		case "channel_spacing_sec":
			n, err := toInt(v)
			if err != nil || n < 0 {
				return fmt.Errorf("%s: must be non-negative integer", k)
			}
			cfg.Safety.ChannelSpacingSec = n
		case "max_tx_per_10min":
			n, err := toInt(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.Safety.MaxTXPer10Min = n
		case "max_tx_per_hour":
			n, err := toInt(v)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			cfg.Safety.MaxTXPerHour = n
		}
	}
	return nil
}
