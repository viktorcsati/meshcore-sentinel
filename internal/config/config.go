package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config holds the full runtime configuration for meshcore-sentinel.
type Config struct {
	BotName          string        `json:"bot_name"`
	BotPubKey        string        `json:"bot_pubkey"`
	ObserveOnly      bool          `json:"observe_only"`
	CaptureMode      string        `json:"capture_mode"`
	LogRXRaw         bool          `json:"log_rx_raw"`
	LogAdverts       bool          `json:"log_adverts"`
	LogOtherChannels bool          `json:"log_other_channels"`
	AllowedChannels  []string      `json:"allowed_channels"`
	Bridge           BridgeConfig  `json:"bridge"`
	Safety           SafetyConfig  `json:"safety"`
	Storage          StorageConfig `json:"storage"`
	API              APIConfig     `json:"api"`
}

// BridgeConfig controls the supervised meshcore_py stdio child process.
type BridgeConfig struct {
	Command         string `json:"command"`
	Script          string `json:"script"`
	Mode            string `json:"mode"`
	SerialPort      string `json:"serial_port"`
	BaudRate        int    `json:"baud_rate"`
	BLEAddress      string `json:"ble_address"`
	TCPAddress      string `json:"tcp_address"`
	AutoReconnect   bool   `json:"auto_reconnect"`
	ReconnectMinSec int    `json:"reconnect_min_sec"`
	ReconnectMaxSec int    `json:"reconnect_max_sec"`
}

// SafetyConfig defines trigger matching, reply bounds, and EU_868 TX rate limits.
type SafetyConfig struct {
	Triggers          []string `json:"triggers"`
	ReplyTemplate     string   `json:"reply_template"`
	MaxTriggerLen     int      `json:"max_trigger_len"`
	MaxReplyBytes     int      `json:"max_reply_bytes"`
	MaxSenderLen      int      `json:"max_sender_len"`
	MaxResponseHops   int      `json:"max_response_hops"`
	JitterMinMs       int      `json:"jitter_min_ms"`
	JitterMaxMs       int      `json:"jitter_max_ms"`
	DedupWindowSec    int      `json:"dedup_window_sec"`
	SenderCooldownSec int      `json:"sender_cooldown_sec"`
	ChannelSpacingSec int      `json:"channel_spacing_sec"`
	MaxTXPer10Min     int      `json:"max_tx_per_10min"`
	MaxTXPerHour      int      `json:"max_tx_per_hour"`
}

// StorageConfig configures RAM-first buffering, gzip rotation, and disk caps.
type StorageConfig struct {
	DataDir              string `json:"data_dir"`
	FlushIntervalSec     int    `json:"flush_interval_sec"`
	FlushMaxBytes        int    `json:"flush_max_bytes"`
	MaxStorageMB         int    `json:"max_storage_mb"`
	RetentionDays        int    `json:"retention_days"`
	SummaryRetentionDays int    `json:"summary_retention_days"`
}

// APIConfig configures the read-only LAN HTTP export API.
type APIConfig struct {
	Enabled     bool   `json:"enabled"`
	Listen      string `json:"listen"`
	BearerToken string `json:"bearer_token"`
}

// Default returns safe EU_868, SSD-friendly, observe-only defaults.
func Default() Config {
	return Config{
		BotName:          "NHPing",
		ObserveOnly:      true,
		CaptureMode:      "all",
		LogRXRaw:         true,
		LogAdverts:       true,
		LogOtherChannels: true,
		AllowedChannels:  []string{"#ping"},
		Bridge: BridgeConfig{
			Command:         "python3",
			Script:          "bridge/meshcore_bridge.py",
			Mode:            "serial",
			SerialPort:      "/dev/ttyUSB0",
			BaudRate:        115200,
			AutoReconnect:   true,
			ReconnectMinSec: 5,
			ReconnectMaxSec: 60,
		},
		Safety: SafetyConfig{
			Triggers:          []string{"ping", "ping?", "!ping", "test", "test?", "echo", "check", "radio check"},
			ReplyTemplate:     "Pong @{sender} | {hops}h {path} | SNR {snr}dB RSSI {rssi}",
			MaxTriggerLen:     32,
			MaxReplyBytes:     135,
			MaxSenderLen:      14,
			MaxResponseHops:   6,
			JitterMinMs:       1500,
			JitterMaxMs:       3500,
			DedupWindowSec:    15,
			SenderCooldownSec: 60,
			ChannelSpacingSec: 15,
			MaxTXPer10Min:     6,
			MaxTXPerHour:      20,
		},
		Storage: StorageConfig{
			DataDir:              "data",
			FlushIntervalSec:     900,
			FlushMaxBytes:        262144,
			MaxStorageMB:         64,
			RetentionDays:        30,
			SummaryRetentionDays: 365,
		},
		API: APIConfig{
			Enabled: true,
			Listen:  "0.0.0.0:8090",
		},
	}
}

// Load reads a JSON config file layered on top of Default() and validates it.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Save validates cfg and writes it atomically to path as indented JSON.
func Save(path string, cfg Config) error {
	if path == "" {
		return errors.New("config path is empty")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename config: %w", err)
	}
	return nil
}

// Validate checks safety, capture, bridge, and storage constraints.
func (c Config) Validate() error {
	if c.CaptureMode != "all" && c.CaptureMode != "ping_only" {
		return fmt.Errorf("invalid capture_mode %q (want 'all' or 'ping_only')", c.CaptureMode)
	}
	if len(c.AllowedChannels) == 0 {
		return errors.New("allowed_channels must not be empty")
	}
	mode := strings.ToLower(strings.TrimSpace(c.Bridge.Mode))
	if mode != "serial" && mode != "ble" && mode != "tcp" && mode != "mock" {
		return fmt.Errorf("invalid bridge.mode %q (want serial, ble, tcp, or mock)", c.Bridge.Mode)
	}
	if c.Bridge.ReconnectMinSec < 0 || c.Bridge.ReconnectMaxSec < 0 || (c.Bridge.ReconnectMaxSec > 0 && c.Bridge.ReconnectMinSec > c.Bridge.ReconnectMaxSec) {
		return errors.New("bridge reconnect_min_sec and reconnect_max_sec range invalid")
	}
	if c.Safety.MaxReplyBytes < 32 || c.Safety.MaxReplyBytes > 150 {
		return fmt.Errorf("safety.max_reply_bytes must be 32..150 (got %d)", c.Safety.MaxReplyBytes)
	}
	if c.Safety.JitterMinMs < 0 || c.Safety.JitterMaxMs < c.Safety.JitterMinMs {
		return errors.New("safety jitter range invalid")
	}
	if c.Safety.MaxResponseHops < 0 || c.Safety.MaxTXPer10Min < 0 || c.Safety.MaxTXPerHour < 0 {
		return errors.New("safety hop and TX limits must be non-negative")
	}
	if c.Storage.FlushIntervalSec <= 0 || c.Storage.FlushMaxBytes <= 0 || c.Storage.MaxStorageMB <= 0 {
		return errors.New("storage flush_interval_sec, flush_max_bytes, and max_storage_mb must be positive")
	}
	return nil
}
