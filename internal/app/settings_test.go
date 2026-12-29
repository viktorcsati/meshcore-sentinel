package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestRunnerChannelsFromSelfInfoAndFallback(t *testing.T) {
	r, _ := newTestRunner(t, true)

	// Before self_info, Channels falls back to configured AllowedChannels with Idx=-1.
	fallback := r.Channels()
	if len(fallback) != 1 || fallback[0].Idx != -1 || fallback[0].Name != "#ping" {
		t.Fatalf("expected fallback [#ping idx=-1], got %+v", fallback)
	}

	r.handleEvent(protocol.InboundEvent{
		Type:    protocol.EventSelfInfo,
		BotName: "NeonHedgehog",
		Channels: []protocol.ChannelInfo{
			{Idx: 5, Name: "#ping"},
			{Idx: 0, Name: "Public"},
		},
	})

	chs := r.Channels()
	if len(chs) != 2 || chs[0].Idx != 0 || chs[0].Name != "Public" || chs[1].Idx != 5 || chs[1].Name != "#ping" {
		t.Fatalf("expected sorted channels [0:Public, 5:#ping], got %+v", chs)
	}
}

func TestUpdateSettingsLiveToggleAndPersistence(t *testing.T) {
	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.json")
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = true
	cfg.Storage.DataDir = t.TempDir()
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("config.Save: %v", err)
	}

	r, mockTr := newTestRunner(t, true)
	r.SetConfigPath(cfgPath)

	// Invalid update must be rejected without mutating live config.
	if _, err := r.UpdateSettings(map[string]interface{}{"max_reply_bytes": float64(999)}); err == nil {
		t.Fatal("expected validation error for max_reply_bytes=999")
	}
	if _, err := r.UpdateSettings(map[string]interface{}{"reply_template": "   "}); err == nil {
		t.Fatal("expected validation error for empty reply_template")
	}

	// Switch to live auto-reply on #test-ch with custom trigger "!check" and custom reply_template.
	updated, err := r.UpdateSettings(map[string]interface{}{
		"observe_only":     false,
		"allowed_channels": []interface{}{"#test-ch"},
		"triggers":         []interface{}{"!check"},
		"reply_template":   "CustomPong @{sender} | {channel} | {snr}dB",
		"max_reply_bytes":  float64(120),
	})
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updated["observe_only"] != false || updated["config_persisted"] != true || updated["reply_template"] != "CustomPong @{sender} | {channel} | {snr}dB" {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}
	if r.StatusProvider().Health()["observe_only"] != false {
		t.Fatal("Health() must reflect live observe_only=false toggle")
	}

	// Verify config.json on disk persisted the update cleanly.
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"observe_only": false`) || !strings.Contains(string(raw), `"#test-ch"`) || !strings.Contains(string(raw), `"CustomPong @{sender}`) {
		t.Fatalf("config.json did not persist settings:\n%s", string(raw))
	}

	// Trigger on newly configured channel & trigger must emit custom TX now.
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelIdx: 3, ChannelName: "#test-ch", Sender: "bob", Text: "!check", SNR: 4.5,
	})
	if sent := mockTr.Sent(); len(sent) != 1 || sent[0].ChannelIdx != 3 || sent[0].Text != "CustomPong @bob | #test-ch | 4.5dB" {
		t.Fatalf("expected 1 custom live TX on slot 3 after settings update, got %+v", sent)
	}
}

func TestSendChannelMessageDisconnectedAndConnected(t *testing.T) {
	r, mockTr := newTestRunner(t, true)

	// Not connected yet (selfInfoReceived=true, mockTr.Connected()=true vs closed transport).
	_ = mockTr.Close()
	err := r.SendChannelMessage(0, "hello")
	if !errors.Is(err, api.ErrRadioDisconnected) {
		t.Fatalf("expected ErrRadioDisconnected when transport closed, got %v", err)
	}

	// Re-open fresh runner with connected mock transport.
	r2, mockTr2 := newTestRunner(t, true)
	r2.handleEvent(protocol.InboundEvent{
		Type:     protocol.EventSelfInfo,
		BotName:  "NeonHedgehog",
		Channels: []protocol.ChannelInfo{{Idx: 0, Name: "Public"}},
	})

	if err := r2.SendChannelMessage(0, "  hello mesh  "); err != nil {
		t.Fatalf("SendChannelMessage: %v", err)
	}
	sent := mockTr2.Sent()
	if len(sent) != 1 || sent[0].ChannelIdx != 0 || sent[0].Text != "hello mesh" {
		t.Fatalf("unexpected outbound command: %+v", sent)
	}

	dates := r2.collector.BufferedDates()
	lines := r2.collector.BufferedLinesForDate(dates[0])
	if len(lines) != 2 {
		t.Fatalf("expected self_info + manual_tx in buffer, got %d", len(lines))
	}
	var rec protocol.RecordedEvent
	if err := json.Unmarshal([]byte(lines[1]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Decision != "manual_tx" || rec.Event.ChannelName != "Public" || rec.Event.Sender != "NeonHedgehog" {
		t.Fatalf("unexpected recorded manual_tx event: %+v", rec)
	}
}
