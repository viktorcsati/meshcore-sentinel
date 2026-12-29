package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestNewCollector_InitialState(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := NewCollector(cfg, "all", true, true, true)

	if c == nil {
		t.Fatal("NewCollector returned nil")
	}

	stats := c.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0, got %v", stats["buffered_count"])
	}
	if stats["buffered_bytes"].(int64) != 0 {
		t.Errorf("expected buffered_bytes=0, got %v", stats["buffered_bytes"])
	}
	if stats["disk_bytes"].(int64) != 0 {
		t.Errorf("expected disk_bytes=0, got %v", stats["disk_bytes"])
	}
	if stats["last_flush_at"] != nil {
		t.Errorf("expected last_flush_at=nil, got %v", stats["last_flush_at"])
	}
}

func TestAddEvent_BuffersEvents(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := NewCollector(cfg, "all", true, true, true)

	ev := protocol.RecordedEvent{
		SchemaVersion: 1,
		RecordedAt:    time.Now().UTC().Format(time.RFC3339),
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "hello",
			Sender:    "alice",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
	}

	err := c.AddEvent(ev)
	if err != nil {
		t.Fatalf("AddEvent failed: %v", err)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1, got %v", stats["buffered_count"])
	}
	if stats["buffered_bytes"].(int64) <= 0 {
		t.Errorf("expected buffered_bytes > 0, got %v", stats["buffered_bytes"])
	}
}

func TestAddEvent_PingOnlyMode_FiltersNonPing(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := NewCollector(cfg, "ping_only", true, true, true)

	pingEv := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "!ping test",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
	}

	nonPingEv := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "hello world",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
	}

	err := c.AddEvent(pingEv)
	if err != nil {
		t.Fatalf("AddEvent ping failed: %v", err)
	}

	err = c.AddEvent(nonPingEv)
	if err != nil {
		t.Fatalf("AddEvent non-ping failed: %v", err)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1 (only ping), got %v", stats["buffered_count"])
	}
}

func TestAddEvent_PingOnlyMode_AllowsReplied(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := NewCollector(cfg, "ping_only", true, true, true)

	ev := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "some message",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
		Decision: protocol.DecisionReplied,
	}

	err := c.AddEvent(ev)
	if err != nil {
		t.Fatalf("AddEvent replied failed: %v", err)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 1 {
		t.Errorf("expected buffered_count=1 (replied event), got %v", stats["buffered_count"])
	}
}

func TestAddEvent_LogRXRawFalse_DropsRXLog(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := NewCollector(cfg, "all", false, true, true) // logRXRaw=false

	ev := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      protocol.EventRXLogData,
			Text:      "raw data",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
	}

	err := c.AddEvent(ev)
	if err != nil {
		t.Fatalf("AddEvent failed: %v", err)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0 (RX dropped), got %v", stats["buffered_count"])
	}
}

func TestAddEvent_LogAdvertsFalse_DropsAdvert(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := NewCollector(cfg, "all", true, false, true) // logAdverts=false

	ev := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      protocol.EventAdvert,
			Text:      "advert message",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
	}

	err := c.AddEvent(ev)
	if err != nil {
		t.Fatalf("AddEvent failed: %v", err)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0 (advert dropped), got %v", stats["buffered_count"])
	}
}

func TestFlush_WritesNDJSONFile(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.StorageConfig{DataDir: tmpDir, FlushMaxBytes: 1024}
	c := NewCollector(cfg, "all", true, true, true)

	// Inject a fixed clock for deterministic filename.
	fixedTime := time.Date(2025, 3, 15, 10, 30, 0, 0, time.UTC)
	c.clock = func() time.Time { return fixedTime }

	ev1 := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "first",
			Timestamp: fixedTime.Format(time.RFC3339),
		},
	}
	ev2 := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "second",
			Timestamp: fixedTime.Format(time.RFC3339),
		},
	}

	err := c.AddEvent(ev1)
	if err != nil {
		t.Fatalf("AddEvent ev1 failed: %v", err)
	}
	err = c.AddEvent(ev2)
	if err != nil {
		t.Fatalf("AddEvent ev2 failed: %v", err)
	}

	err = c.Flush()
	if err != nil {
		t.Fatalf("Flush failed: %v", err)
	}

	expectedPath := filepath.Join(tmpDir, "events", "2025-03-15.jsonl")
	data, err := os.ReadFile(expectedPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Errorf("expected 2 lines in file, got %d", len(lines))
	}

	var decoded1, decoded2 protocol.RecordedEvent
	err = json.Unmarshal([]byte(lines[0]), &decoded1)
	if err != nil {
		t.Fatalf("Unmarshal line 0 failed: %v", err)
	}
	if decoded1.Event.Text != "first" {
		t.Errorf("expected text='first', got '%s'", decoded1.Event.Text)
	}

	err = json.Unmarshal([]byte(lines[1]), &decoded2)
	if err != nil {
		t.Fatalf("Unmarshal line 1 failed: %v", err)
	}
	if decoded2.Event.Text != "second" {
		t.Errorf("expected text='second', got '%s'", decoded2.Event.Text)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0 after flush, got %v", stats["buffered_count"])
	}
	if stats["last_flush_at"] == nil {
		t.Error("expected last_flush_at to be set after flush")
	}
}

func TestAutoFlush_TriggersOnThreshold(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.StorageConfig{DataDir: tmpDir, FlushMaxBytes: 50} // Very low threshold
	c := NewCollector(cfg, "all", true, true, true)

	fixedTime := time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC)
	c.clock = func() time.Time { return fixedTime }

	// Add events until auto-flush triggers.
	for i := 0; i < 5; i++ {
		ev := protocol.RecordedEvent{
			SchemaVersion: 1,
			Event: protocol.InboundEvent{
				Type:      "channel_msg",
				Text:      strings.Repeat("x", 20), // Each event ~30+ bytes
				Timestamp: fixedTime.Format(time.RFC3339),
			},
		}
		err := c.AddEvent(ev)
		if err != nil {
			t.Fatalf("AddEvent %d failed: %v", i, err)
		}
	}

	stats := c.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected auto-flush to trigger (buffered_count=0), got %v", stats["buffered_count"])
	}

	expectedPath := filepath.Join(tmpDir, "events", "2025-03-15.jsonl")
	if _, err := os.Stat(expectedPath); os.IsNotExist(err) {
		t.Error("expected file to exist after auto-flush")
	}
}

func TestClose_FlushesAndIsIdempotent(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.StorageConfig{DataDir: tmpDir}
	c := NewCollector(cfg, "all", true, true, true)

	ev := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "test",
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		},
	}

	err := c.AddEvent(ev)
	if err != nil {
		t.Fatalf("AddEvent failed: %v", err)
	}

	err = c.Close()
	if err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	stats := c.Stats()
	if stats["buffered_count"] != 0 {
		t.Errorf("expected buffered_count=0 after Close, got %v", stats["buffered_count"])
	}

	// Second close should be idempotent.
	err = c.Close()
	if err != nil {
		t.Fatalf("Second Close failed: %v", err)
	}
}

func TestStats_LastFlushAt_NilBeforeFirstFlush(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := NewCollector(cfg, "all", true, true, true)

	stats := c.Stats()
	if stats["last_flush_at"] != nil {
		t.Errorf("expected last_flush_at=nil before flush, got %v", stats["last_flush_at"])
	}
}

func TestStats_LastFlushAt_RFC3339AfterFlush(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.StorageConfig{DataDir: tmpDir}
	c := NewCollector(cfg, "all", true, true, true)

	fixedTime := time.Date(2025, 3, 15, 14, 30, 45, 0, time.UTC)
	c.clock = func() time.Time { return fixedTime }

	ev := protocol.RecordedEvent{
		SchemaVersion: 1,
		Event: protocol.InboundEvent{
			Type:      "channel_msg",
			Text:      "test",
			Timestamp: fixedTime.Format(time.RFC3339),
		},
	}

	err := c.AddEvent(ev)
	if err != nil {
		t.Fatalf("AddEvent failed: %v", err)
	}

	err = c.Flush()
	if err != nil {
		t.Fatalf("Flush failed: %v", err)
	}

	stats := c.Stats()
	lastFlush, ok := stats["last_flush_at"].(string)
	if !ok {
		t.Fatal("expected last_flush_at to be a string")
	}

	parsedTime, err := time.Parse(time.RFC3339, lastFlush)
	if err != nil {
		t.Fatalf("failed to parse RFC3339 timestamp: %v", err)
	}

	if !parsedTime.Equal(fixedTime) {
		t.Errorf("expected last_flush_at=%v, got %v", fixedTime, parsedTime)
	}
}

func TestIsPingEvent(t *testing.T) {
	tests := []struct {
		name     string
		event    protocol.RecordedEvent
		expected bool
	}{
		{
			name: "ping in type",
			event: protocol.RecordedEvent{
				Event: protocol.InboundEvent{Type: "ping_request"},
			},
			expected: true,
		},
		{
			name: "ping in text",
			event: protocol.RecordedEvent{
				Event: protocol.InboundEvent{Text: "!ping hello"},
			},
			expected: true,
		},
		{
			name: "no ping",
			event: protocol.RecordedEvent{
				Event: protocol.InboundEvent{Type: "channel_msg", Text: "hello"},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsPingEvent(tt.event)
			if result != tt.expected {
				t.Errorf("IsPingEvent() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestShouldLogChannel(t *testing.T) {
	tests := []struct {
		name             string
		event            protocol.InboundEvent
		logRXRaw         bool
		logAdverts       bool
		logOtherChannels bool
		expected         bool
	}{
		{
			name:             "rx_log_data with logRXRaw=true",
			event:            protocol.InboundEvent{Type: protocol.EventRXLogData},
			logRXRaw:         true,
			logAdverts:       false,
			logOtherChannels: false,
			expected:         true,
		},
		{
			name:             "rx_log_data with logRXRaw=false",
			event:            protocol.InboundEvent{Type: protocol.EventRXLogData},
			logRXRaw:         false,
			logAdverts:       false,
			logOtherChannels: false,
			expected:         false,
		},
		{
			name:             "advert with logAdverts=true",
			event:            protocol.InboundEvent{Type: protocol.EventAdvert},
			logRXRaw:         false,
			logAdverts:       true,
			logOtherChannels: false,
			expected:         true,
		},
		{
			name:             "advert with logAdverts=false",
			event:            protocol.InboundEvent{Type: protocol.EventAdvert},
			logRXRaw:         false,
			logAdverts:       false,
			logOtherChannels: false,
			expected:         false,
		},
		{
			name:             "other channel with logOtherChannels=true",
			event:            protocol.InboundEvent{Type: "channel_msg"},
			logRXRaw:         false,
			logAdverts:       false,
			logOtherChannels: true,
			expected:         true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ShouldLogChannel(tt.event, tt.logRXRaw, tt.logAdverts, tt.logOtherChannels)
			if result != tt.expected {
				t.Errorf("ShouldLogChannel() = %v, expected %v", result, tt.expected)
			}
		})
	}
}

func TestBufferedDatesAndLines_ClearedAfterFlush(t *testing.T) {
	cfg := config.StorageConfig{
		DataDir:       t.TempDir(),
		FlushMaxBytes: 1 << 20,
	}
	c := NewCollector(cfg, "all", true, true, true)

	ev1 := protocol.RecordedEvent{
		SchemaVersion: 1,
		RecordedAt:    "2026-12-28T23:55:00Z",
		Event:         protocol.InboundEvent{Type: "status", Status: "connected"},
	}
	ev2 := protocol.RecordedEvent{
		SchemaVersion: 1,
		RecordedAt:    "2026-12-29T00:05:00Z",
		Event:         protocol.InboundEvent{Type: "channel_msg", ChannelName: "#ping", Text: "ping"},
	}
	if err := c.AddEvent(ev1); err != nil {
		t.Fatalf("AddEvent ev1: %v", err)
	}
	if err := c.AddEvent(ev2); err != nil {
		t.Fatalf("AddEvent ev2: %v", err)
	}

	dates := c.BufferedDates()
	if len(dates) != 2 || dates[0] != "2026-12-29" || dates[1] != "2026-12-28" {
		t.Fatalf("unexpected buffered dates: %v", dates)
	}
	lines29 := c.BufferedLinesForDate("2026-12-29")
	if len(lines29) != 1 {
		t.Fatalf("expected 1 line for 2026-12-29, got %d", len(lines29))
	}
	lines28 := c.BufferedLinesForDate("2026-12-28")
	if len(lines28) != 1 {
		t.Fatalf("expected 1 line for 2026-12-28, got %d", len(lines28))
	}

	if err := c.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if got := c.BufferedDates(); len(got) != 0 {
		t.Fatalf("expected no buffered dates after flush, got %v", got)
	}
	if got := c.BufferedLinesForDate("2026-12-29"); len(got) != 0 {
		t.Fatalf("expected no buffered lines after flush, got %v", got)
	}
}
