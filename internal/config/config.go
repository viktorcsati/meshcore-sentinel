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
	BotName          string           `json:"bot_name"`
	BotPubKey        string           `json:"bot_pubkey"`
	ObserveOnly      bool             `json:"observe_only"`
	CaptureMode      string           `json:"capture_mode"`
	LogRXRaw         bool             `json:"log_rx_raw"`
	LogAdverts       bool             `json:"log_adverts"`
	LogOtherChannels bool             `json:"log_other_channels"`
	AllowedChannels  []string         `json:"allowed_channels"`
	Bridge           BridgeConfig     `json:"bridge"`
	Safety           SafetyConfig     `json:"safety"`
	Storage          StorageConfig    `json:"storage"`
	API              APIConfig        `json:"api"`
	Repeaters        []RepeaterConfig `json:"repeaters,omitempty"`
}

// RepeaterConfig configures periodic battery and telemetry polling for a remote MeshCore repeater.
type RepeaterConfig struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	PubKey          string `json:"pubkey"`
	AuthMode        string `json:"auth_mode,omitempty"`
	Password        string `json:"password,omitempty"`
	PasswordEnv     string `json:"password_env,omitempty"`
	Enabled         bool   `json:"enabled"`
	PollIntervalSec int    `json:"poll_interval_sec"`
	PathMode        string `json:"path_mode,omitempty"`
	Path            string `json:"path,omitempty"`
	CapacityMAh     int    `json:"capacity_mah"`
	EmptyMV         int    `json:"empty_mv"`
	FullMV          int    `json:"full_mv"`
	RetentionDays   int    `json:"retention_days"`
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

// ApplyRepeaterDefaults fills omitted repeater thresholds and intervals with safe RAK WisMesh 3200 mAh defaults.
func (c *Config) ApplyRepeaterDefaults() {
	for i := range c.Repeaters {
		rc := &c.Repeaters[i]
		rc.ID = strings.TrimSpace(rc.ID)
		rc.Name = strings.TrimSpace(rc.Name)
		rc.PubKey = strings.ToLower(strings.TrimSpace(rc.PubKey))
		if rc.Name == "" {
			rc.Name = rc.ID
		}
		if rc.PollIntervalSec == 0 {
			rc.PollIntervalSec = 3600
		}
		if rc.CapacityMAh == 0 {
			rc.CapacityMAh = 3200
		}
		if rc.EmptyMV == 0 {
			rc.EmptyMV = 3300
		}
		if rc.FullMV == 0 {
			rc.FullMV = 4190
		}
		if rc.RetentionDays == 0 {
			rc.RetentionDays = 365
		}
		rc.AuthMode = strings.ToLower(strings.TrimSpace(rc.AuthMode))
		if rc.AuthMode == "" {
			if strings.TrimSpace(rc.Password) != "" || strings.TrimSpace(rc.PasswordEnv) != "" {
				rc.AuthMode = "password"
			} else {
				rc.AuthMode = "acl"
			}
		}
		if rc.AuthMode == "acl" {
			rc.Password = ""
			rc.PasswordEnv = ""
		}
		rc.PathMode = strings.ToLower(strings.TrimSpace(rc.PathMode))
		if rc.PathMode == "" {
			rc.PathMode = "direct"
		}
		if rc.PathMode == "custom" {
			if norm, err := NormalizeRepeaterPath(rc.Path); err == nil {
				rc.Path = norm
			} else {
				rc.Path = strings.ToLower(strings.TrimSpace(rc.Path))
			}
		} else {
			rc.Path = ""
		}
	}
}

// NormalizeRepeaterPath parses comma/space-separated 1-, 2-, or 3-byte hex hop prefixes into a canonical list.
func NormalizeRepeaterPath(raw string) (string, error) {
	fields := strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool {
		return r == ',' || r == ';' || r == '>' || r == ' ' || r == '\t' || r == '\n'
	})
	if len(fields) == 0 {
		return "", errors.New("custom path requires at least one hex hop prefix")
	}
	hopLen := 0
	totalBytes := 0
	out := make([]string, 0, len(fields))
	for _, tok := range fields {
		h := strings.ToLower(strings.TrimSpace(tok))
		if len(h) != 2 && len(h) != 4 && len(h) != 6 {
			return "", fmt.Errorf("invalid hop %q: expected 2, 4, or 6 hex characters (1-3 bytes)", tok)
		}
		if !isValidHexString(h) {
			return "", fmt.Errorf("invalid non-hex hop %q", tok)
		}
		if hopLen == 0 {
			hopLen = len(h)
		} else if len(h) != hopLen {
			return "", fmt.Errorf("inconsistent hop prefix sizes (%d vs %d hex chars)", hopLen, len(h))
		}
		totalBytes += len(h) / 2
		out = append(out, h)
	}
	if totalBytes > 64 {
		return "", fmt.Errorf("custom path exceeds 64-byte MeshCore limit (%d bytes)", totalBytes)
	}
	return strings.Join(out, ","), nil
}

// HasRepeaterSecrets reports whether any configured repeater carries an inline password.
func (c Config) HasRepeaterSecrets() bool {
	for _, rc := range c.Repeaters {
		if strings.TrimSpace(rc.Password) != "" {
			return true
		}
	}
	return false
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
	cfg.ApplyRepeaterDefaults()
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Save validates cfg and writes it atomically to path as indented JSON.
// Uses mode 0600 when repeater passwords are stored in config.json.
func Save(path string, cfg Config) error {
	if path == "" {
		return errors.New("config path is empty")
	}
	cfg.ApplyRepeaterDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')
	mode := os.FileMode(0644)
	if cfg.HasRepeaterSecrets() {
		mode = 0600
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, mode); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename config: %w", err)
	}
	_ = os.Chmod(path, mode)
	return nil
}

func isValidHexString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return len(s) > 0
}

// Validate checks safety, capture, bridge, and storage constraints.
func (c Config) Validate() error {
	c.ApplyRepeaterDefaults()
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
	seenIDs := make(map[string]bool, len(c.Repeaters))
	for i, rc := range c.Repeaters {
		if rc.ID == "" {
			return fmt.Errorf("repeaters[%d].id must not be empty", i)
		}
		if seenIDs[rc.ID] {
			return fmt.Errorf("duplicate repeater id %q", rc.ID)
		}
		seenIDs[rc.ID] = true
		if len(rc.PubKey) < 12 || !isValidHexString(rc.PubKey) {
			return fmt.Errorf("repeaters[%d].pubkey must be hex (>= 12 chars)", i)
		}
		if rc.PollIntervalSec < 300 {
			return fmt.Errorf("repeaters[%d].poll_interval_sec must be >= 300 (got %d)", i, rc.PollIntervalSec)
		}
		if rc.EmptyMV < 2000 || rc.FullMV <= rc.EmptyMV {
			return fmt.Errorf("repeaters[%d] invalid voltage bounds empty=%d full=%d", i, rc.EmptyMV, rc.FullMV)
		}
		if rc.CapacityMAh < 0 || rc.RetentionDays <= 0 {
			return fmt.Errorf("repeaters[%d] capacity_mah must be >=0 and retention_days >0", i)
		}
		if rc.AuthMode != "acl" && rc.AuthMode != "password" {
			return fmt.Errorf("repeaters[%d].auth_mode %q invalid (want acl or password)", i, rc.AuthMode)
		}
		switch rc.PathMode {
		case "direct", "flood", "radio":
		case "custom":
			if _, err := NormalizeRepeaterPath(rc.Path); err != nil {
				return fmt.Errorf("repeaters[%d].path: %w", i, err)
			}
		default:
			return fmt.Errorf("repeaters[%d].path_mode %q invalid (want direct, custom, flood, or radio)", i, rc.PathMode)
		}
	}
	return nil
}
