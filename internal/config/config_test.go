package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultInvariants(t *testing.T) {
	cfg := Default()
	if !cfg.ObserveOnly {
		t.Fatal("default ObserveOnly must be true")
	}
	if cfg.CaptureMode != "all" {
		t.Fatalf("unexpected CaptureMode: %q", cfg.CaptureMode)
	}
	if cfg.Storage.FlushIntervalSec != 900 || cfg.Storage.MaxStorageMB != 64 {
		t.Fatalf("unexpected storage defaults: %+v", cfg.Storage)
	}
	if cfg.Safety.MaxResponseHops != 6 || cfg.Safety.MaxReplyBytes != 135 {
		t.Fatalf("unexpected safety defaults: %+v", cfg.Safety)
	}
	if !cfg.Bridge.AutoReconnect || cfg.Bridge.ReconnectMinSec != 5 || cfg.Bridge.ReconnectMaxSec != 60 {
		t.Fatalf("unexpected bridge reconnect defaults: %+v", cfg.Bridge)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Default() failed validation: %v", err)
	}
}

func TestLoadOverridesAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.json")
	content := `{"bot_name":"TestBot","observe_only":false,"capture_mode":"ping_only","bridge":{"mode":"ble","ble_address":"AA:BB"}}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.BotName != "TestBot" || cfg.ObserveOnly || cfg.CaptureMode != "ping_only" || cfg.Bridge.Mode != "ble" {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}
	if cfg.Storage.MaxStorageMB != 64 {
		t.Fatalf("expected unset fields to preserve Default(), got MaxStorageMB=%d", cfg.Storage.MaxStorageMB)
	}
	bad := Default()
	bad.Safety.MaxReplyBytes = 200
	if err := bad.Validate(); err == nil {
		t.Fatal("expected MaxReplyBytes=200 to fail validation")
	}
	bad = Default()
	bad.AllowedChannels = nil
	if err := bad.Validate(); err == nil {
		t.Fatal("expected empty AllowedChannels to fail validation")
	}
}
