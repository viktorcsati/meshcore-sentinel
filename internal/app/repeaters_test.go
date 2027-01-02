package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

func TestRunnerRepeaterPollAndTelemetryIngestion(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")

	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.Storage.DataDir = filepath.Join(dir, "data")
	cfg.Repeaters = []config.RepeaterConfig{
		{
			ID:              "hu-bu-xiv-furedi",
			Name:            "HU-BU-XIV-Furedi",
			PubKey:          "11447e5798dd9778344468bb2119300338a8a48a9a331eeaae7cff0f1d57d165",
			Password:        "super-secret-pass",
			Enabled:         true,
			PollIntervalSec: 3600,
			CapacityMAh:     3200,
			EmptyMV:         3300,
			FullMV:          4190,
			RetentionDays:   365,
		},
	}

	runner, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.SetConfigPath(cfgPath)

	mockTr := runner.transport.(*transport.MockTransport)
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	runner.nowFunc = func() time.Time { return now }

	// Connect bridge via self_info.
	runner.handleEvent(protocol.InboundEvent{
		Type:    protocol.EventSelfInfo,
		BotName: "NHPing",
	})

	// Trigger due repeater poll directly.
	runner.pollDueRepeaters(context.Background())

	cmds := mockTr.Sent()
	if len(cmds) != 1 || cmds[0].Cmd != protocol.CmdPollRepeater || cmds[0].RepeaterID != "hu-bu-xiv-furedi" {
		t.Fatalf("expected 1 poll_repeater command, got %+v", cmds)
	}
	if cmds[0].Password != "super-secret-pass" || cmds[0].PathMode != "direct" || cmds[0].Path != "" {
		t.Fatalf("expected resolved password and default direct path in bridge command, got mode=%q path=%q", cmds[0].PathMode, cmds[0].Path)
	}

	// Second call within 1h interval must NOT send another poll.
	runner.pollDueRepeaters(context.Background())
	if len(mockTr.Sent()) != 1 {
		t.Fatalf("expected 1 total poll command within interval, got %d", len(mockTr.Sent()))
	}

	// Manual PollRepeater within 30s must rate-limit cleanly.
	if err := runner.PollRepeater("hu-bu-xiv-furedi"); err == nil || !strings.Contains(err.Error(), "rate-limited") {
		t.Fatalf("expected rate-limit error on immediate manual poll, got %v", err)
	}

	// Feed telemetry event back from bridge.
	okVal := true
	tempVal := 7.8
	runner.handleEvent(protocol.InboundEvent{
		Type:       protocol.EventRepeaterTelemetry,
		Timestamp:  now.Format(time.RFC3339),
		RepeaterID: "hu-bu-xiv-furedi",
		PubKey:     cfg.Repeaters[0].PubKey,
		OK:         &okVal,
		BatteryMV:  3910,
		TempC:      &tempVal,
		LastSNR:    11.0,
		LastRSSI:   -81,
		UptimeSec:  360000,
	})

	ovs := runner.RepeatersOverview()
	if len(ovs) != 1 || !ovs[0].HasPassword || ovs[0].Latest == nil || ovs[0].Latest.BatteryMV != 3910 {
		t.Fatalf("unexpected RepeatersOverview: %+v", ovs)
	}
	wantNext1h := now.Add(time.Hour).UTC().Format(time.RFC3339)
	if ovs[0].LastPollAt != now.UTC().Format(time.RFC3339) || ovs[0].NextPollAt != wantNext1h {
		t.Fatalf("expected LastPollAt=%s NextPollAt=%s, got last=%s next=%s", now.UTC().Format(time.RFC3339), wantNext1h, ovs[0].LastPollAt, ovs[0].NextPollAt)
	}
	if ovs[0].Forecast.TempCurrentC == nil || *ovs[0].Forecast.TempCurrentC != 7.8 {
		t.Fatalf("expected TempCurrentC=7.8, got %+v", ovs[0].Forecast.TempCurrentC)
	}

	// Upsert without password preserves existing stored secret.
	updated, err := runner.UpsertRepeater(config.RepeaterConfig{
		ID:              "hu-bu-xiv-furedi",
		Name:            "Furedi Roof",
		PubKey:          cfg.Repeaters[0].PubKey,
		Enabled:         true,
		PollIntervalSec: 1800,
		PathMode:        "custom",
		Path:            "598b, e737",
		CapacityMAh:     3200,
		EmptyMV:         3300,
		FullMV:          4190,
		RetentionDays:   365,
	})
	if err != nil || !updated.HasPassword || updated.PollIntervalSec != 1800 || updated.Name != "Furedi Roof" || updated.PathMode != "custom" || updated.Path != "598b,e737" {
		t.Fatalf("UpsertRepeater unexpected result: %+v err=%v", updated, err)
	}
	wantNext30m := now.Add(30 * time.Minute).UTC().Format(time.RFC3339)
	if updated.NextPollAt != wantNext30m {
		t.Fatalf("expected updated NextPollAt=%s, got %s", wantNext30m, updated.NextPollAt)
	}
	histOv, _, err := runner.RepeaterHistory("hu-bu-xiv-furedi", 24)
	if err != nil || histOv.LastPollAt != updated.LastPollAt || histOv.NextPollAt != wantNext30m {
		t.Fatalf("expected RepeaterHistory to match poll schedule (%s / %s), got (%s / %s) err=%v", updated.LastPollAt, wantNext30m, histOv.LastPollAt, histOv.NextPollAt, err)
	}

	// Disabled repeater clears NextPollAt.
	disabledOv, err := runner.UpsertRepeater(config.RepeaterConfig{
		ID:              "hu-bu-xiv-furedi",
		Name:            "Furedi Roof",
		PubKey:          cfg.Repeaters[0].PubKey,
		Enabled:         false,
		PollIntervalSec: 1800,
		PathMode:        "custom",
		Path:            "598b, e737",
		CapacityMAh:     3200,
		EmptyMV:         3300,
		FullMV:          4190,
		RetentionDays:   365,
	})
	if err != nil || disabledOv.NextPollAt != "" {
		t.Fatalf("expected disabled repeater NextPollAt to be empty, got %q err=%v", disabledOv.NextPollAt, err)
	}

	// DryRun blocks polling even if enabled.
	runner.SetDryRun(true)
	now = now.Add(2 * time.Hour)
	runner.pollDueRepeaters(context.Background())
	if len(mockTr.Sent()) != 1 {
		t.Fatalf("expected dryRun to block pollDueRepeaters, got %d cmds", len(mockTr.Sent()))
	}

	// Switching auth_mode to "acl" clears old stored password and dispatches keyless polls.
	runner.SetDryRun(false)
	aclUpdated, err := runner.UpsertRepeater(config.RepeaterConfig{
		ID:              "hu-bu-xiv-furedi",
		Name:            "Furedi Roof",
		PubKey:          cfg.Repeaters[0].PubKey,
		AuthMode:        "acl",
		Enabled:         true,
		PollIntervalSec: 1800,
		PathMode:        "direct",
		CapacityMAh:     3200,
		EmptyMV:         3300,
		FullMV:          4190,
		RetentionDays:   365,
	})
	if err != nil || aclUpdated.AuthMode != "acl" || aclUpdated.HasPassword {
		t.Fatalf("expected acl mode to clear password, got %+v err=%v", aclUpdated, err)
	}
	now = now.Add(2 * time.Hour)
	runner.pollDueRepeaters(context.Background())
	cmdsAfter := mockTr.Sent()
	if len(cmdsAfter) != 2 || cmdsAfter[1].AuthMode != "acl" || cmdsAfter[1].Password != "" {
		t.Fatalf("expected keyless acl poll command, got %+v", cmdsAfter)
	}
}
