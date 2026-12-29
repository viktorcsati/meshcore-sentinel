package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

func newDedupRunner(t *testing.T, dataDir string, observeOnly bool, now time.Time) (*Runner, *transport.MockTransport) {
	t.Helper()
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = observeOnly
	cfg.API.Enabled = false
	cfg.Storage.DataDir = dataDir
	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	r.sleepFunc = func(time.Duration) {}
	r.nowFunc = func() time.Time { return now }
	return r, r.transport.(*transport.MockTransport)
}

func TestDedupAcrossRestartsAndFreshSenderTimestamp(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Now().UTC()
	ts := now.Unix()

	r1, _ := newDedupRunner(t, dataDir, true, now)
	r1.handleEvent(protocol.InboundEvent{Type: protocol.EventSelfInfo, BotName: "NeonHedgehog"})
	r1.handleEvent(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelIdx: 0, ChannelName: "Public",
		Sender: "Edizon2", Text: "Cau Gm", PathLen: 6, SNR: 11, SenderTimestamp: ts,
	})
	_ = r1.shutdown(context.Background())

	// Second Runner sharing DataDir must drop identical SenderTimestamp replay.
	r2, _ := newDedupRunner(t, dataDir, true, now.Add(5*time.Minute))
	r2.handleEvent(protocol.InboundEvent{Type: protocol.EventSelfInfo, BotName: "NeonHedgehog"})
	r2.handleEvent(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelIdx: 0, ChannelName: "Public",
		Sender: "Edizon2", Text: "Cau Gm", PathLen: 6, SNR: 11, SenderTimestamp: ts,
	})

	// Fresh transmission with newer SenderTimestamp MUST still be recorded.
	r2.handleEvent(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelIdx: 0, ChannelName: "Public",
		Sender: "Edizon2", Text: "Cau Gm", PathLen: 6, SNR: 11, SenderTimestamp: ts + 300,
	})
	_ = r2.shutdown(context.Background())

	date := now.Format("2006-01-02")
	raw, err := os.ReadFile(filepath.Join(dataDir, "events", date+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var rec protocol.RecordedEvent
		if json.Unmarshal([]byte(ln), &rec) == nil && rec.Event.Type == protocol.EventChannelMsg {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("expected 2 channel_msg records (1 original + 1 fresh), got %d:\n%s", count, string(raw))
	}
}

func TestDedupSeedsFromPreUpgradeEventsFileOnConnectSync(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Now().UTC()
	date := now.Format("2006-01-02")
	evDir := filepath.Join(dataDir, "events")
	if err := os.MkdirAll(evDir, 0755); err != nil {
		t.Fatal(err)
	}
	preUpgradeLine := `{"schema_version":1,"recorded_at":"` + now.Add(-time.Hour).Format(time.RFC3339) + `","event":{"type":"channel_msg","ts":"` + now.Add(-time.Hour).Format(time.RFC3339) + `","channel_name":"Public","sender":"Edizon2","text":"Cau Gm","path_len":6,"snr":11},"hops":6,"snr":11,"decision":"ignored"}` + "\n"
	if err := os.WriteFile(filepath.Join(evDir, date+".jsonl"), []byte(preUpgradeLine), 0644); err != nil {
		t.Fatal(err)
	}

	r, _ := newDedupRunner(t, dataDir, true, now)
	r.handleEvent(protocol.InboundEvent{Type: protocol.EventSelfInfo, BotName: "NeonHedgehog"})

	// Replay with SenderTimestamp during connect sync window must be suppressed.
	r.handleEvent(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelIdx: 0, ChannelName: "Public",
		Sender: "Edizon2", Text: "Cau Gm", PathLen: 6, SNR: 11, SenderTimestamp: now.Add(-time.Hour).Unix(),
	})
	// Replay without SenderTimestamp during connect sync window must also be suppressed.
	r.handleEvent(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelIdx: 0, ChannelName: "Public",
		Sender: "Edizon2", Text: "Cau Gm", PathLen: 6, SNR: 11,
	})

	for _, ln := range r.collector.BufferedLinesForDate(date) {
		var rec protocol.RecordedEvent
		if json.Unmarshal([]byte(ln), &rec) == nil && rec.Event.Type == protocol.EventChannelMsg {
			t.Fatalf("expected pre-upgrade replay to be suppressed, got %s", ln)
		}
	}
}

func TestStaleBacklogGuardBlocksLiveTX(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Now().UTC()
	r, mockTr := newDedupRunner(t, dataDir, false, now)

	// Stale #ping message (10 minutes old) must NOT trigger RF TX in live mode.
	r.handleEvent(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelIdx: 5, ChannelName: "#ping",
		Sender: "Alice", Text: "ping", SenderTimestamp: now.Add(-10 * time.Minute).Unix(),
	})

	if sent := mockTr.Sent(); len(sent) != 0 {
		t.Fatalf("expected 0 TX for stale backlog message, got %+v", sent)
	}
	lines := r.collector.BufferedLinesForDate(now.Format("2006-01-02"))
	if len(lines) != 1 || !strings.Contains(lines[0], `"decision":"ignored_stale"`) || !strings.Contains(lines[0], `"suppress_reason":"stale_backlog"`) {
		t.Fatalf("expected ignored_stale record, got %v", lines)
	}
}
