package storage

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// buildTestEvents returns a deterministic slice of RecordedEvents with known values.
func buildTestEvents() []protocol.RecordedEvent {
	base := time.Date(2025, 3, 15, 10, 0, 0, 0, time.UTC)
	return []protocol.RecordedEvent{
		{SchemaVersion: 1, RecordedAt: base.Format(time.RFC3339), Event: protocol.InboundEvent{Type: "channel_msg", Sender: "alice"}, Hops: 0, PathHashes: []string{"rptA"}, SNR: 2.5, RSSI: -45, Decision: protocol.DecisionReplied},
		{SchemaVersion: 1, RecordedAt: base.Add(1 * time.Hour).Format(time.RFC3339), Event: protocol.InboundEvent{Type: "channel_msg", Sender: "bob"}, Hops: 1, PathHashes: []string{"rptA", "rptB"}, SNR: -3.0, RSSI: -90, Decision: protocol.DecisionIgnored},
		{SchemaVersion: 1, RecordedAt: base.Add(2 * time.Hour).Format(time.RFC3339), Event: protocol.InboundEvent{Type: "channel_msg", Sender: "alice"}, Hops: 2, PathHashes: []string{"rptA"}, SNR: 7.8, RSSI: -60, Decision: protocol.DecisionReplied},
		{SchemaVersion: 1, RecordedAt: base.Add(3 * time.Hour).Format(time.RFC3339), Event: protocol.InboundEvent{Type: "channel_msg", Sender: "charlie"}, Hops: 3, PathHashes: []string{"rptC"}, SNR: 10.2, RSSI: -100, Decision: protocol.DecisionIgnored},
	}
}

// writeTestJSONL marshals events to a temp .jsonl file and returns the path.
func writeTestJSONL(t *testing.T, dir string, date string, events []protocol.RecordedEvent) string {
	t.Helper()
	path := filepath.Join(dir, date+".jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, ev := range events {
		line, _ := json.Marshal(ev)
		f.Write(line)
		f.WriteString("\n")
	}
	return path
}

// runDigest generates a summary from fixture events and returns it.
func runDigest(t *testing.T, topN int) DigestOutput {
	t.Helper()
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}
	writeTestJSONL(t, dataDir, "2025-03-15", buildTestEvents())

	gen := NewDigestGenerator(config.StorageConfig{DataDir: dataDir})
	if err := gen.Generate("2025-03-15", topN); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dataDir, "summaries", "2025-03-15.summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var out DigestOutput
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDigestGenerator_HourlyCounts(t *testing.T) {
	out := runDigest(t, 5)
	want := map[string]int{"10": 1, "11": 1, "12": 1, "13": 1}
	if len(out.HourlyCounts) != len(want) {
		t.Fatalf("expected %d hourly buckets, got %d: %v", len(want), len(out.HourlyCounts), out.HourlyCounts)
	}
	for k, v := range want {
		if out.HourlyCounts[k] != v {
			t.Errorf("hourly_counts[%s]: expected %d, got %d", k, v, out.HourlyCounts[k])
		}
	}
}

func TestDigestGenerator_EventTotals(t *testing.T) {
	out := runDigest(t, 5)
	if out.EventTotals["channel_msg"] != 4 {
		t.Errorf("event_totals[channel_msg]: expected 4, got %d", out.EventTotals["channel_msg"])
	}
	total := 0
	for _, v := range out.EventTotals {
		total += v
	}
	if total != 4 {
		t.Errorf("total events: expected 4, got %d", total)
	}
	if out.DecisionTotals[protocol.DecisionReplied] != 2 || out.DecisionTotals[protocol.DecisionIgnored] != 2 {
		t.Errorf("decision_totals: expected replied=2 ignored=2, got %v", out.DecisionTotals)
	}
}

func TestDigestGenerator_SNRStats(t *testing.T) {
	out := runDigest(t, 5)
	const tol = 0.01
	if math.Abs(out.SNRStats.Min-(-3.0)) > tol {
		t.Errorf("SNR min: expected -3.0, got %f", out.SNRStats.Min)
	}
	if math.Abs(out.SNRStats.Max-10.2) > tol {
		t.Errorf("SNR max: expected 10.2, got %f", out.SNRStats.Max)
	}
	expectedAvg := (2.5 + (-3.0) + 7.8 + 10.2) / 4.0
	if math.Abs(out.SNRStats.Avg-expectedAvg) > tol {
		t.Errorf("SNR avg: expected %.4f, got %f", expectedAvg, out.SNRStats.Avg)
	}
}

func TestDigestGenerator_RSSIStats(t *testing.T) {
	out := runDigest(t, 5)
	if int(out.RSSIStats.Min) != -100 {
		t.Errorf("RSSI min: expected -100, got %d", int(out.RSSIStats.Min))
	}
	if int(out.RSSIStats.Max) != -45 {
		t.Errorf("RSSI max: expected -45, got %d", int(out.RSSIStats.Max))
	}
	expectedAvg := float64(-45-90-60-100) / 4.0
	if math.Abs(out.RSSIStats.Avg-expectedAvg) > 0.01 {
		t.Errorf("RSSI avg: expected %.2f, got %f", expectedAvg, out.RSSIStats.Avg)
	}
}

func TestDigestGenerator_HopHistogram(t *testing.T) {
	out := runDigest(t, 5)
	want := map[int]int{0: 1, 1: 1, 2: 1, 3: 1}
	if len(out.HopHistogram) != len(want) {
		t.Fatalf("expected %d hop buckets, got %d: %v", len(want), len(out.HopHistogram), out.HopHistogram)
	}
	for k, v := range want {
		if out.HopHistogram[k] != v {
			t.Errorf("hop_histogram[%d]: expected %d, got %d", k, v, out.HopHistogram[k])
		}
	}
}

func TestDigestGenerator_TopRepeaters(t *testing.T) {
	out := runDigest(t, 5)
	if len(out.TopRepeaterHashes) == 0 || out.TopRepeaterHashes[0] != "rptA" {
		t.Errorf("top_repeater_hashes: expected rptA first, got %v", out.TopRepeaterHashes)
	}
}

func TestDigestGenerator_TopSenders(t *testing.T) {
	out := runDigest(t, 5)
	if len(out.TopSenders) == 0 || out.TopSenders[0] != "alice" {
		t.Errorf("top_senders: expected alice first, got %v", out.TopSenders)
	}
}
