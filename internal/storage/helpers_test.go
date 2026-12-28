package storage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// makeEvent creates a deterministic RecordedEvent for testing.
// makeEvent creates a deterministic RecordedEvent for testing.
func makeEvent(eventType, text string) protocol.RecordedEvent {
	now := time.Date(2025, 3, 15, 10, 30, 0, 0, time.UTC)
	return protocol.RecordedEvent{
		SchemaVersion: 1,
		RecordedAt:    now.Format(time.RFC3339),
		Event: protocol.InboundEvent{
			Type:        eventType,
			Timestamp:   now.Format(time.RFC3339),
			ChannelIdx:  len(text), // Use length as deterministic channel index
			ChannelName: text,
			Text:        text,
			Sender:      "test-sender",
		},
	}
}

// readNDJSONLines reads an NDJSON file and parses each line into a RecordedEvent.
func readNDJSONLines(t *testing.T, path string) []protocol.RecordedEvent {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read NDJSON file %s: %v", path, err)
	}

	var events []protocol.RecordedEvent
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(data, 1024*1024) // 1MB buffer for large files

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev protocol.RecordedEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			t.Fatalf("failed to unmarshal NDJSON line: %v", err)
		}
		events = append(events, ev)
	}

	if err := scanner.Err(); err != nil {
		t.Fatalf("scanner error reading %s: %v", path, err)
	}

	return events
}

// newTestCollector creates a Collector with isolated temp directory and deterministic clock.
func newTestCollector(t *testing.T, cfg config.StorageConfig, captureMode string, logRXRaw, logAdverts, logOtherChannels bool) *Collector {
	t.Helper()

	tmpDir := t.TempDir()
	cfg.DataDir = tmpDir

	c := NewCollector(cfg, captureMode, logRXRaw, logAdverts, logOtherChannels)

	// Inject deterministic clock for reproducible filenames.
	fixedTime := time.Date(2025, 3, 15, 10, 30, 0, 0, time.UTC)
	c.clock = func() time.Time { return fixedTime }

	return c
}
