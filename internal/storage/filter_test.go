package storage

import (
	"testing"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// TestPingOnlyCaptureMode verifies that when capture_mode is 'ping_only', only ping-type events are captured.
func TestPingOnlyCaptureMode(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := newTestCollector(t, cfg, "ping_only", true, true, true)

	// Ping event should be captured.
	pingEv := makeEvent("channel_msg", "!ping test")
	if err := c.AddEvent(pingEv); err != nil {
		t.Fatalf("AddEvent ping failed: %v", err)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1 (ping captured), got %v", stats["buffered_count"])
	}

	// Non-ping event should be dropped.
	nonPingEv := makeEvent("channel_msg", "hello world")
	if err := c.AddEvent(nonPingEv); err != nil {
		t.Fatalf("AddEvent non-ping failed: %v", err)
	}

	stats = c.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1 (non-ping dropped), got %v", stats["buffered_count"])
	}

	// Replied event should also be captured even if not ping.
	repliedEv := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "some message",
			Timestamp: "2025-03-15T10:30:00Z",
		},
		Decision: protocol.DecisionReplied,
	}
	if err := c.AddEvent(repliedEv); err != nil {
		t.Fatalf("AddEvent replied failed: %v", err)
	}

	stats = c.Stats()
	if stats["buffered_count"] != 2 {
		t.Errorf("expected buffered_count=2 (ping + replied), got %v", stats["buffered_count"])
	}
}

// TestLogRXRawToggle verifies raw RX events are filtered when log_rx_raw is false.
func TestLogRXRawToggle(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}

	// With logRXRaw=false, rx_log_data should be dropped.
	c1 := newTestCollector(t, cfg, "all", false, true, true)
	rxEvent := makeEvent(protocol.EventRXLogData, "raw")
	if err := c1.AddEvent(rxEvent); err != nil {
		t.Fatalf("AddEvent rx failed: %v", err)
	}

	stats := c1.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0 (rx dropped when logRXRaw=false), got %v", stats["buffered_count"])
	}

	// With logRXRaw=true, rx_log_data should be captured.
	c2 := newTestCollector(t, cfg, "all", true, true, true)
	if err := c2.AddEvent(rxEvent); err != nil {
		t.Fatalf("AddEvent rx failed: %v", err)
	}

	stats = c2.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1 (rx captured when logRXRaw=true), got %v", stats["buffered_count"])
	}
}

// TestLogAdvertsAndOtherChannelsToggles verifies advert and other-channel filtering respects toggles.
func TestLogAdvertsAndOtherChannelsToggles(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}

	// Test logAdverts toggle.
	c1 := newTestCollector(t, cfg, "all", true, false, true) // logAdverts=false
	advertEvent := makeEvent(protocol.EventAdvert, "adv")
	if err := c1.AddEvent(advertEvent); err != nil {
		t.Fatalf("AddEvent advert failed: %v", err)
	}

	stats := c1.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0 (advert dropped when logAdverts=false), got %v", stats["buffered_count"])
	}

	c2 := newTestCollector(t, cfg, "all", true, true, true) // logAdverts=true
	if err := c2.AddEvent(advertEvent); err != nil {
		t.Fatalf("AddEvent advert failed: %v", err)
	}

	stats = c2.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1 (advert captured when logAdverts=true), got %v", stats["buffered_count"])
	}

	// Test logOtherChannels toggle.
	c3 := newTestCollector(t, cfg, "all", true, true, false) // logOtherChannels=false
	channelEvent := makeEvent("channel_msg", "chan")
	if err := c3.AddEvent(channelEvent); err != nil {
		t.Fatalf("AddEvent channel failed: %v", err)
	}

	stats = c3.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0 (channel dropped when logOtherChannels=false), got %v", stats["buffered_count"])
	}

	c4 := newTestCollector(t, cfg, "all", true, true, true) // logOtherChannels=true
	if err := c4.AddEvent(channelEvent); err != nil {
		t.Fatalf("AddEvent channel failed: %v", err)
	}

	stats = c4.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1 (channel captured when logOtherChannels=true), got %v", stats["buffered_count"])
	}
}
