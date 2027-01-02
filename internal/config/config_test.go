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

func TestRepeaterConfigValidationAndSecretPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.json")

	cfg := Default()
	cfg.Repeaters = []RepeaterConfig{
		{
			ID:       "hu-bu-xiv-furedi",
			Name:     "HU-BU-XIV-Furedi",
			PubKey:   "11447E5798DD9778344468BB2119300338A8A48A9A331EEAAE7CFF0F1D57D165",
			Password: "secret-admin-pass",
			Enabled:  true,
		},
	}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save with repeater failed: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 file permissions when repeater password set, got %o", info.Mode().Perm())
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved config failed: %v", err)
	}
	rc := loaded.Repeaters[0]
	if rc.PubKey != "11447e5798dd9778344468bb2119300338a8a48a9a331eeaae7cff0f1d57d165" {
		t.Fatalf("expected lowercased pubkey, got %q", rc.PubKey)
	}
	if rc.PollIntervalSec != 3600 || rc.CapacityMAh != 3200 || rc.EmptyMV != 3300 || rc.FullMV != 4190 || rc.RetentionDays != 365 {
		t.Fatalf("unexpected repeater defaults: %+v", rc)
	}
	if rc.PathMode != "direct" || rc.Path != "" {
		t.Fatalf("expected default path_mode=direct and empty path, got mode=%q path=%q", rc.PathMode, rc.Path)
	}
	if rc.AuthMode != "password" {
		t.Fatalf("expected inferred auth_mode=password when secret provided, got %q", rc.AuthMode)
	}

	// Default keyless repeater uses auth_mode=acl, and switching to acl clears stored secrets.
	aclCfg := Default()
	aclCfg.Repeaters = []RepeaterConfig{
		{ID: "r-acl-default", PubKey: "11447e5798dd"},
		{ID: "r-acl-clear", PubKey: "11447e5798dd", AuthMode: "acl", Password: "old-password", PasswordEnv: "OLD_ENV"},
	}
	aclCfg.ApplyRepeaterDefaults()
	if err := aclCfg.Validate(); err != nil {
		t.Fatalf("expected valid acl repeaters: %v", err)
	}
	if aclCfg.Repeaters[0].AuthMode != "acl" || aclCfg.Repeaters[1].Password != "" || aclCfg.Repeaters[1].PasswordEnv != "" {
		t.Fatalf("unexpected acl defaults/clearing: %+v", aclCfg.Repeaters)
	}

	// Custom hop widths (1B, 2B, 3B) normalize cleanly.
	customCfg := Default()
	customCfg.Repeaters = []RepeaterConfig{
		{ID: "r-1b", PubKey: "11447e5798dd", PathMode: "custom", Path: "AB, CD"},
		{ID: "r-2b", PubKey: "11447e5798dd", PathMode: "custom", Path: "598B > e737"},
		{ID: "r-3b", PubKey: "11447e5798dd", PathMode: "custom", Path: "11447E"},
	}
	customCfg.ApplyRepeaterDefaults()
	if err := customCfg.Validate(); err != nil {
		t.Fatalf("expected valid custom hop widths to pass: %v", err)
	}
	if customCfg.Repeaters[0].Path != "ab,cd" || customCfg.Repeaters[1].Path != "598b,e737" || customCfg.Repeaters[2].Path != "11447e" {
		t.Fatalf("unexpected normalized paths: %+v", customCfg.Repeaters)
	}

	for _, tc := range []RepeaterConfig{
		{ID: "bad-mode", PubKey: "11447e5798dd", PathMode: "bogus"},
		{ID: "empty-custom", PubKey: "11447e5798dd", PathMode: "custom", Path: ""},
		{ID: "mixed-width", PubKey: "11447e5798dd", PathMode: "custom", Path: "ab,598b"},
		{ID: "non-hex", PubKey: "11447e5798dd", PathMode: "custom", Path: "zzzz"},
	} {
		chk := Default()
		chk.Repeaters = []RepeaterConfig{tc}
		if err := chk.Validate(); err == nil {
			t.Fatalf("expected %s to fail validation", tc.ID)
		}
	}

	bad := Default()
	bad.Repeaters = []RepeaterConfig{{ID: "r1", PubKey: "not-hex!", PollIntervalSec: 3600, EmptyMV: 3300, FullMV: 4190, RetentionDays: 30}}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected invalid hex pubkey to fail validation")
	}

	badInterval := Default()
	badInterval.Repeaters = []RepeaterConfig{{ID: "r1", PubKey: "11447e5798dd", PollIntervalSec: 60, EmptyMV: 3300, FullMV: 4190, RetentionDays: 30}}
	if err := badInterval.Validate(); err == nil {
		t.Fatal("expected poll_interval_sec < 300 to fail validation")
	}
}
