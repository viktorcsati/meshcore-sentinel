package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestDigestAccumulator_AddEvent(t *testing.T) {
	acc := NewDigestAccumulator()

	now := time.Date(2025, 3, 15, 14, 30, 0, 0, time.UTC)
	ev := protocol.RecordedEvent{
		SchemaVersion: 1,
		RecordedAt:    now.Format(time.RFC3339),
		Event: protocol.InboundEvent{
			Type:   "channel_msg",
			Sender: "alice",
		},
		Hops:       2,
		PathHashes: []string{"a1b2", "c3d4"},
		SNR:        5.5,
		RSSI:       -80,
		Decision:   protocol.DecisionReplied,
	}

	acc.AddEvent(ev)

	if acc.hourlyCounts["14"] != 1 {
		t.Errorf("expected hourly count 1 for hour 14, got %d", acc.hourlyCounts["14"])
	}
	if acc.eventTotals["channel_msg"] != 1 {
		t.Errorf("expected event total 1 for channel_msg, got %d", acc.eventTotals["channel_msg"])
	}
	if acc.decisionTotals[protocol.DecisionReplied] != 1 {
		t.Errorf("expected decision total 1 for replied, got %d", acc.decisionTotals[protocol.DecisionReplied])
	}
	if acc.snrCount != 1 || acc.snrSum != 5.5 {
		t.Errorf("expected snr count=1 sum=5.5, got count=%d sum=%f", acc.snrCount, acc.snrSum)
	}
	if acc.rssiCount != 1 || acc.rssiSum != -80 {
		t.Errorf("expected rssi count=1 sum=-80, got count=%d sum=%d", acc.rssiCount, acc.rssiSum)
	}
	if acc.hopHistogram[2] != 1 {
		t.Errorf("expected hop histogram 2->1, got %d", acc.hopHistogram[2])
	}
	if acc.repeaterCounts["a1b2"] != 1 || acc.repeaterCounts["c3d4"] != 1 {
		t.Errorf("expected repeater counts a1b2=1 c3d4=1")
	}
	if acc.senderCounts["alice"] != 1 {
		t.Errorf("expected sender count alice=1, got %d", acc.senderCounts["alice"])
	}
}

func TestDigestAccumulator_Summary_Empty(t *testing.T) {
	acc := NewDigestAccumulator()
	out := acc.Summary("2025-03-15", 5)

	if out.Date != "2025-03-15" {
		t.Errorf("expected date 2025-03-15, got %s", out.Date)
	}
	if len(out.HourlyCounts) != 0 {
		t.Errorf("expected empty hourly counts")
	}
	if out.SNRStats.Min != 0 || out.SNRStats.Avg != 0 || out.SNRStats.Max != 0 {
		t.Errorf("expected zero SNR stats for empty accumulator")
	}
	if out.RSSIStats.Min != 0 || out.RSSIStats.Avg != 0 || out.RSSIStats.Max != 0 {
		t.Errorf("expected zero RSSI stats for empty accumulator")
	}
	if len(out.TopRepeaterHashes) != 0 || len(out.TopSenders) != 0 {
		t.Errorf("expected empty top lists")
	}
}

func TestTopNFromMap(t *testing.T) {
	m := map[string]int{
		"a": 5,
		"b": 3,
		"c": 8,
		"d": 1,
		"e": 3,
	}

	top2 := topNFromMap(m, 2)
	if len(top2) != 2 {
		t.Fatalf("expected 2 items, got %d", len(top2))
	}
	if top2[0] != "c" || top2[1] != "a" {
		t.Errorf("expected [c a], got %v", top2)
	}

	top3 := topNFromMap(m, 3)
	if len(top3) != 3 {
		t.Fatalf("expected 3 items, got %d", len(top3))
	}
	// b and e both have count 3; tie-break alphabetically -> b before e
	if top3[0] != "c" || top3[1] != "a" || top3[2] != "b" {
		t.Errorf("expected [c a b], got %v", top3)
	}

	topAll := topNFromMap(m, 10)
	if len(topAll) != 5 {
		t.Errorf("expected 5 items when n > map size, got %d", len(topAll))
	}
}

func TestDigestGenerator_Generate(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	summariesDir := filepath.Join(dataDir, "summaries")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}

	date := "2025-03-15"
	inputPath := filepath.Join(dataDir, date+".jsonl")

	now := time.Date(2025, 3, 15, 10, 0, 0, 0, time.UTC)
	events := []protocol.RecordedEvent{
		{
			SchemaVersion: 1,
			RecordedAt:    now.Format(time.RFC3339),
			Event:         protocol.InboundEvent{Type: "channel_msg", Sender: "alice"},
			Hops:          1,
			PathHashes:    []string{"hash1"},
			SNR:           6.0,
			RSSI:          -70,
			Decision:      protocol.DecisionReplied,
		},
		{
			SchemaVersion: 1,
			RecordedAt:    now.Add(1 * time.Hour).Format(time.RFC3339),
			Event:         protocol.InboundEvent{Type: "channel_msg", Sender: "bob"},
			Hops:          2,
			PathHashes:    []string{"hash1", "hash2"},
			SNR:           4.0,
			RSSI:          -90,
			Decision:      protocol.DecisionIgnored,
		},
	}

	f, err := os.Create(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		line, _ := json.Marshal(ev)
		f.Write(line)
		f.WriteString("\n")
	}
	f.Close()

	cfg := config.StorageConfig{DataDir: dataDir}
	gen := NewDigestGenerator(cfg)

	if err := gen.Generate(date, 5); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	outputPath := filepath.Join(summariesDir, date+".summary.json")
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}

	var out DigestOutput
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("failed to unmarshal summary: %v", err)
	}

	if out.Date != date {
		t.Errorf("expected date %s, got %s", date, out.Date)
	}
	if out.HourlyCounts["10"] != 1 || out.HourlyCounts["11"] != 1 {
		t.Errorf("expected hourly counts 10->1 and 11->1")
	}
	if out.EventTotals["channel_msg"] != 2 {
		t.Errorf("expected event total channel_msg=2, got %d", out.EventTotals["channel_msg"])
	}
	if out.DecisionTotals[protocol.DecisionReplied] != 1 || out.DecisionTotals[protocol.DecisionIgnored] != 1 {
		t.Errorf("expected decision totals replied=1 ignored=1")
	}
	if out.SNRStats.Min != 4.0 || out.SNRStats.Max != 6.0 {
		t.Errorf("expected SNR min=4 max=6, got min=%f max=%f", out.SNRStats.Min, out.SNRStats.Max)
	}
	if out.RSSIStats.Min != -90 || out.RSSIStats.Max != -70 {
		t.Errorf("expected RSSI min=-90 max=-70, got min=%f max=%f", out.RSSIStats.Min, out.RSSIStats.Max)
	}
	if len(out.TopRepeaterHashes) < 1 || out.TopRepeaterHashes[0] != "hash1" {
		t.Errorf("expected top repeater hash1 first, got %v", out.TopRepeaterHashes)
	}
	if len(out.TopSenders) < 2 {
		t.Errorf("expected at least 2 senders")
	}
}

func TestDigestGenerator_Generate_EmptyFile(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	summariesDir := filepath.Join(dataDir, "summaries")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}

	date := "2025-03-16"
	inputPath := filepath.Join(dataDir, date+".jsonl")
	f, err := os.Create(inputPath)
	if err != nil {
		t.Fatal(err)
	}
	f.Close() // Empty file

	cfg := config.StorageConfig{DataDir: dataDir}
	gen := NewDigestGenerator(cfg)

	if err := gen.Generate(date, 3); err != nil {
		t.Fatalf("Generate on empty file failed: %v", err)
	}

	outputPath := filepath.Join(summariesDir, date+".summary.json")
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}

	var out DigestOutput
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("failed to unmarshal summary: %v", err)
	}

	if len(out.HourlyCounts) != 0 || len(out.EventTotals) != 0 {
		t.Errorf("expected zero-valued summary for empty file")
	}
}
