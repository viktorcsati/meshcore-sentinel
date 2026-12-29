package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

func newSupervisedTestRunner(t *testing.T, autoReconnect bool) *Runner {
	t.Helper()
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.Bridge.AutoReconnect = autoReconnect
	cfg.Bridge.ReconnectMinSec = 1
	cfg.Bridge.ReconnectMaxSec = 4
	cfg.ObserveOnly = true
	cfg.API.Enabled = false
	cfg.Storage.DataDir = t.TempDir()

	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	r.autoReconnect = autoReconnect
	r.backoffWait = func(ctx context.Context, _ time.Duration) bool {
		return ctx.Err() == nil
	}
	return r
}

func TestSupervisedReconnectRetriesWithBackoff(t *testing.T) {
	r := newSupervisedTestRunner(t, true)
	var mu sync.Mutex
	calls := 0
	var delays []time.Duration

	r.backoffWait = func(ctx context.Context, d time.Duration) bool {
		mu.Lock()
		delays = append(delays, d)
		mu.Unlock()
		return ctx.Err() == nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	connectedCh := make(chan struct{}, 1)
	r.transportFactory = func() (transport.Transport, error) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n <= 2 {
			return nil, errors.New("serial busy")
		}
		tr := transport.NewMockTransport(8)
		tr.Inject(protocol.InboundEvent{Type: protocol.EventSelfInfo, BotName: "NeonHedgehog"})
		go func() {
			time.Sleep(25 * time.Millisecond)
			select {
			case connectedCh <- struct{}{}:
			default:
			}
		}()
		return tr, nil
	}

	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	select {
	case <-connectedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reconnect")
	}

	h := r.StatusProvider().Health()
	if h["radio_connected"] != true || h["bot_name"] != "NeonHedgehog" {
		t.Fatalf("expected connected NeonHedgehog, got %+v", h)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run error: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if calls < 3 || len(delays) < 2 || delays[0] != time.Second || delays[1] != 2*time.Second {
		t.Fatalf("unexpected retry/backoff sequence calls=%d delays=%v", calls, delays)
	}
}

func TestSupervisedStandbyAndLiveToggleResume(t *testing.T) {
	r := newSupervisedTestRunner(t, false)
	var mu sync.Mutex
	calls := 0
	connectedCh := make(chan struct{}, 1)

	r.transportFactory = func() (transport.Transport, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		tr := transport.NewMockTransport(8)
		tr.Inject(protocol.InboundEvent{Type: protocol.EventSelfInfo, BotName: "ResumedBot"})
		go func() {
			time.Sleep(20 * time.Millisecond)
			select {
			case connectedCh <- struct{}{}:
			default:
			}
		}()
		return tr, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	initialCalls := calls
	mu.Unlock()
	if initialCalls != 0 {
		t.Fatalf("expected 0 factory calls while auto_reconnect=false, got %d", initialCalls)
	}

	srv := api.NewServer(r.StatusProvider(), "tok")
	ts := httptest.NewServer(srv.NewMux())
	defer ts.Close()

	// Unauthenticated POST /api/reconnect must fail.
	unauthResp, err := http.Post(ts.URL+"/api/reconnect", "application/json", bytes.NewBufferString(`{"enabled":true}`))
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthResp.StatusCode)
	}

	// Authenticated toggle ON must wake supervised loop and connect.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/reconnect", bytes.NewBufferString(`{"enabled":true,"now":true}`))
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		AutoReconnect bool `json:"auto_reconnect"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !body.AutoReconnect {
		t.Fatalf("expected 200 and auto_reconnect=true, got %d %+v", resp.StatusCode, body)
	}

	select {
	case <-connectedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for resume after POST /api/reconnect")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run error: %v", err)
	}
}

func TestRecordStatusEventDeduplicatesDisconnectedAndCopiesRXLogRF(t *testing.T) {
	r := newSupervisedTestRunner(t, false)

	// Consecutive disconnected events (e.g. bridge status + supervisor status) yield only one.
	r.recordStatusEvent(protocol.InboundEvent{Type: protocol.EventStatus, Status: "disconnected"})
	r.recordStatus("disconnected")
	r.recordStatus("disconnected")

	// Connected resets the lastStatus, so a subsequent disconnected is recorded again.
	r.handleEvent(protocol.InboundEvent{Type: protocol.EventSelfInfo, BotName: "NHPing"})
	r.recordStatus("disconnected")

	// RX log event must populate Hops, PathHashes, SNR, RSSI on RecordedEvent.
	r.handleEvent(protocol.InboundEvent{
		Type:       protocol.EventRXLogData,
		PathLen:    2,
		PathHashes: []string{"ab", "cd"},
		SNR:        6.5,
		RSSI:       -88,
		PacketHash: "deadbeef",
	})

	dates := r.collector.BufferedDates()
	if len(dates) != 1 {
		t.Fatalf("expected 1 buffered date, got %v", dates)
	}
	lines := r.collector.BufferedLinesForDate(dates[0])
	// Expected: 1st disconnected, self_info, 2nd disconnected, rx_log_data => 4 total.
	if len(lines) != 4 {
		t.Fatalf("expected 4 deduplicated events, got %d:\n%s", len(lines), strings.Join(lines, "\n"))
	}

	var rxRec protocol.RecordedEvent
	if err := json.Unmarshal([]byte(lines[3]), &rxRec); err != nil {
		t.Fatalf("unmarshal rx record: %v", err)
	}
	if rxRec.Hops != 2 || len(rxRec.PathHashes) != 2 || rxRec.SNR != 6.5 || rxRec.RSSI != -88 {
		t.Fatalf("expected RX RF fields on RecordedEvent, got %+v", rxRec)
	}
}
