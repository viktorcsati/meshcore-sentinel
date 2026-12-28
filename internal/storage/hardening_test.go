package storage

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestAllowedChannelAlwaysCapturedEvenWhenOtherChannelsOff(t *testing.T) {
	cfg := config.StorageConfig{DataDir: t.TempDir()}
	c := newTestCollector(t, cfg, "all", true, true, false) // log_other_channels=false

	ping := makeEvent(protocol.EventChannelMsg, "ping")
	ping.Event.ChannelName = "#ping"
	general := makeEvent(protocol.EventChannelMsg, "hello")
	general.Event.ChannelName = "#general"

	if err := c.AddEvent(ping); err != nil {
		t.Fatal(err)
	}
	if err := c.AddEvent(general); err != nil {
		t.Fatal(err)
	}
	if got := c.Stats()["buffered_count"]; got != 1 {
		t.Fatalf("expected only #ping captured, buffered_count=%v", got)
	}
	c.SetAllowedChannels([]string{"#general"})
	if err := c.AddEvent(general); err != nil {
		t.Fatal(err)
	}
	if got := c.Stats()["buffered_count"]; got != 2 {
		t.Fatalf("expected #general captured after allowlist update, got %v", got)
	}
}

func TestStatusAndSelfInfoAlwaysCaptured(t *testing.T) {
	for _, typ := range []string{protocol.EventStatus, protocol.EventSelfInfo} {
		if !ShouldLogChannel(protocol.InboundEvent{Type: typ}, false, false, false) {
			t.Errorf("expected %s captured", typ)
		}
	}
}

func TestRetentionPrunesCanonicalDatedSummaries(t *testing.T) {
	dir := t.TempDir()
	sumDir := filepath.Join(dir, "summaries")
	if err := os.MkdirAll(sumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldP := filepath.Join(sumDir, "2023-01-01.summary.json")
	newP := filepath.Join(sumDir, "2025-03-01.summary.json")
	for p, mod := range map[string]time.Time{oldP: time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), newP: time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)} {
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	rm := NewRetentionManager(config.StorageConfig{DataDir: dir, SummaryRetentionDays: 365})
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }
	if err := rm.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldP); !os.IsNotExist(err) {
		t.Error("expected old YYYY-MM-DD.summary.json pruned")
	}
	if _, err := os.Stat(newP); err != nil {
		t.Error("expected recent summary kept")
	}
}

func writeDayEvents(t *testing.T, path string, gz bool, evs []protocol.RecordedEvent) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var w interface{ Write([]byte) (int, error) } = f
	if gz {
		zw := gzip.NewWriter(f)
		defer zw.Close()
		w = zw
	}
	for _, ev := range evs {
		line, _ := json.Marshal(ev)
		_, _ = w.Write(append(line, '\n'))
	}
}

func TestDigestReadsCollectorEventsDirActiveAndRotated(t *testing.T) {
	dir := t.TempDir()
	mk := func(sender string) []protocol.RecordedEvent {
		return []protocol.RecordedEvent{{
			SchemaVersion: 1,
			RecordedAt:    "2025-03-15T10:00:00Z",
			Event:         protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: sender},
			Decision:      protocol.DecisionReplied,
		}}
	}
	writeDayEvents(t, filepath.Join(dir, "events", "2025-03-15.jsonl"), false, mk("alice"))
	writeDayEvents(t, filepath.Join(dir, "events", "2025-03-14.jsonl.gz"), true, mk("bob"))

	gen := NewDigestGenerator(config.StorageConfig{DataDir: dir})
	for date, sender := range map[string]string{"2025-03-15": "alice", "2025-03-14": "bob"} {
		if err := gen.Generate(date, 5); err != nil {
			t.Fatalf("Generate(%s): %v", date, err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "summaries", date+".summary.json"))
		if err != nil {
			t.Fatal(err)
		}
		var out DigestOutput
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		if out.EventTotals[protocol.EventChannelMsg] != 1 || len(out.TopSenders) != 1 || out.TopSenders[0] != sender {
			t.Fatalf("%s: unexpected digest %+v", date, out)
		}
	}
}
