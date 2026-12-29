package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/storage"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

// testProvider adapts a storage.Collector to api.StatusProvider for bundle tests.
type testProvider struct{ col *storage.Collector }

func (p testProvider) Health() map[string]interface{} { return nil }
func (p testProvider) StorageStats() map[string]interface{} {
	if p.col != nil {
		return p.col.Stats()
	}
	return nil
}
func (p testProvider) SummariesDir() string { return "" }
func (p testProvider) EventsDir() string    { return "" }

// newTestRunner creates a Runner with mock transport, no-op jitter, and temp data dir.
func newTestRunner(t *testing.T, observeOnly bool) (*Runner, *transport.MockTransport) {
	t.Helper()
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = observeOnly
	cfg.API.Enabled = false
	cfg.Storage.DataDir = t.TempDir()
	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	mockTr := r.transport.(*transport.MockTransport)
	r.sleepFunc = func(d time.Duration) {} // skip jitter in tests
	return r, mockTr
}

func TestDryRunSuppressesTX(t *testing.T) {
	r, mockTr := newTestRunner(t, true)
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: "alice", Text: "ping",
	})
	if sent := mockTr.Sent(); len(sent) != 0 {
		t.Errorf("expected 0 TX in dry-run, got %d", len(sent))
	}
}

func TestLivePingEmitsReply(t *testing.T) {
	r, mockTr := newTestRunner(t, false)
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: "alice", Text: "ping",
	})
	sent := mockTr.Sent()
	if len(sent) != 1 {
		t.Fatalf("expected 1 TX, got %d", len(sent))
	}
	txt := sent[0].Text
	if len(txt) > 135 {
		t.Errorf("reply %d bytes exceeds 135 limit", len(txt))
	}
	for i := 0; i < len(txt); i++ {
		if txt[i] > 127 {
			t.Fatal("non-ASCII byte in reply")
		}
	}
}

func TestBotLoopSuppression(t *testing.T) {
	r, mockTr := newTestRunner(t, false)
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: "NHPing", Text: "ping",
	})
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: "alice", Text: "pong ack snr",
	})
	if sent := mockTr.Sent(); len(sent) != 0 {
		t.Errorf("expected 0 TX for bot/loop suppression, got %d", len(sent))
	}
}

func TestCooldownBlocksRepeat(t *testing.T) {
	r, mockTr := newTestRunner(t, false)
	ev := protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: "alice", Text: "ping",
	}
	r.handleChannelMsg(ev)
	if sent := mockTr.Sent(); len(sent) != 1 {
		t.Fatalf("expected 1 TX on first msg, got %d", len(sent))
	}
	r.handleChannelMsg(ev) // same sender+text within cooldown window
	if sent := mockTr.Sent(); len(sent) != 1 {
		t.Errorf("expected still 1 TX after cooldown block, got %d", len(sent))
	}
}

func TestBundleExportAfterFlush(t *testing.T) {
	r, _ := newTestRunner(t, true)
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: "alice", Text: "ping",
	})
	r.shutdown(context.Background())

	srv := api.NewServer(testProvider{col: r.collector}, "")
	ts := httptest.NewServer(srv.NewMux())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/bundle/latest.tar.gz")
	if err != nil {
		t.Fatalf("GET bundle: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	gzReader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("invalid gzip: %v", err)
	}
	tr := tar.NewReader(gzReader)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar read error: %v", err)
		}
		if hdr.Name == "" {
			t.Fatal("empty tar entry name")
		}
	}
}

func TestRunnerRunContextCancel(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = true
	cfg.API.Enabled = false
	cfg.Storage.DataDir = t.TempDir()

	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()

	err = r.Run(ctx)
	if err != nil {
		t.Errorf("Run returned error: %v", err)
	}
}

func TestRunnerStatusProvider(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = true
	cfg.API.Enabled = false
	cfg.Storage.DataDir = t.TempDir()

	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	sp := r.StatusProvider()
	if sp == nil {
		t.Fatal("StatusProvider returned nil")
	}

	health := sp.Health()
	if health["bot_name"] != cfg.BotName {
		t.Errorf("expected bot_name=%s, got %v", cfg.BotName, health["bot_name"])
	}
	if health["status"] != "ok" {
		t.Errorf("expected status=ok, got %v", health["status"])
	}
	if health["observe_only"] != cfg.ObserveOnly {
		t.Errorf("expected observe_only=%v, got %v", cfg.ObserveOnly, health["observe_only"])
	}
	if health["capture_mode"] != cfg.CaptureMode {
		t.Errorf("expected capture_mode=%s, got %v", cfg.CaptureMode, health["capture_mode"])
	}
	if connected, ok := health["radio_connected"].(bool); !ok || connected {
		t.Errorf("expected radio_connected=false before self_info, got %v", health["radio_connected"])
	}

	r.handleEvent(protocol.InboundEvent{Type: protocol.EventSelfInfo, BotName: "LiveBot"})
	if healthAfter := sp.Health(); healthAfter["radio_connected"] != true || healthAfter["bot_name"] != "LiveBot" {
		t.Errorf("expected radio_connected=true and bot_name=LiveBot after self_info, got %+v", healthAfter)
	}

	stats := sp.StorageStats()
	if stats == nil {
		t.Error("StorageStats returned nil")
	}

	sumDir := sp.SummariesDir()
	if sumDir == "" {
		t.Error("SummariesDir returned empty string")
	}

	evDir := sp.EventsDir()
	if evDir == "" {
		t.Error("EventsDir returned empty string")
	}
}

func TestRunnerHandleEventTypes(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = true
	cfg.API.Enabled = false
	cfg.Storage.DataDir = t.TempDir()

	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	ev1 := protocol.InboundEvent{Type: "self_info", BotName: "TestBot"}
	r.handleEvent(ev1)

	ev2 := protocol.InboundEvent{Type: "rx_log_data", ChannelName: "#ping"}
	r.handleEvent(ev2)

	ev3 := protocol.InboundEvent{Type: "channel_msg", ChannelName: "#ping", Sender: "alice", Text: "ping"}
	r.handleEvent(ev3)

	ev4 := protocol.InboundEvent{Type: "unknown_type"}
	r.handleEvent(ev4)
}

func TestMonitorOnlyChannelOmitsIgnoredDecision(t *testing.T) {
	r, mockTr := newTestRunner(t, false)
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#hungary", Sender: "Spartan088", Text: "Sziasztok!",
	})
	r.handleChannelMsg(protocol.InboundEvent{
		Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: "Zdeno OM4AZL", Text: "ping", PathLen: 9,
	})
	if sent := mockTr.Sent(); len(sent) != 0 {
		t.Fatalf("expected 0 TX, got %d", len(sent))
	}

	lines := r.collector.BufferedLinesForDate(time.Now().UTC().Format("2006-01-02"))
	if len(lines) != 2 {
		t.Fatalf("expected 2 buffered records, got %d", len(lines))
	}
	var rec0, rec1 protocol.RecordedEvent
	if err := json.Unmarshal([]byte(lines[0]), &rec0); err != nil {
		t.Fatalf("unmarshal rec0: %v", err)
	}
	if rec0.Decision != "" || rec0.SuppressReason != "" || rec0.ReplyText != "" {
		t.Errorf("monitor-only record = (dec=%q, reason=%q, reply=%q), want all empty", rec0.Decision, rec0.SuppressReason, rec0.ReplyText)
	}
	if err := json.Unmarshal([]byte(lines[1]), &rec1); err != nil {
		t.Fatalf("unmarshal rec1: %v", err)
	}
	if rec1.Decision != protocol.DecisionIgnored || rec1.SuppressReason != "hops_exceeded_9>6" || rec1.ReplyText != "" {
		t.Errorf("far #ping record = (dec=%q, reason=%q, reply=%q), want (ignored, hops_exceeded_9>6, '')", rec1.Decision, rec1.SuppressReason, rec1.ReplyText)
	}
}
