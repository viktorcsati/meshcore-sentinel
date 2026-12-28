package app

import (
	"context"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

func TestNewRunner(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}
	if r == nil {
		t.Fatal("runner is nil")
	}
	if r.transport == nil {
		t.Error("transport not wired")
	}
	if r.gate == nil {
		t.Error("gate not wired")
	}
	if r.registry == nil {
		t.Error("registry not wired")
	}
	if r.correlator == nil {
		t.Error("correlator not wired")
	}
	if r.collector == nil {
		t.Error("collector not wired")
	}
}

func TestRunInterruptedByContext(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	r, err := NewRunner(cfg)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	err = r.Run(ctx)
	if err != nil {
		t.Errorf("Run returned error: %v", err)
	}
}

func TestHandleSelfInfo(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	r, _ := NewRunner(cfg)
	ev := protocol.InboundEvent{
		Type:      protocol.EventSelfInfo,
		BotName:   "TestBot",
		BotPubKey: "abc123",
	}
	r.handleSelfInfo(ev)
	if !r.selfInfoReceived {
		t.Error("selfInfoReceived flag not set")
	}
}

func TestHandleChannelMsgObserveOnly(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = true
	r, _ := NewRunner(cfg)
	mockTr := r.transport.(*transport.MockTransport)
	ev := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		ChannelName: "#ping",
		Sender:      "user1",
		Text:        "ping",
	}
	r.handleChannelMsg(ev)
	sent := mockTr.Sent()
	if len(sent) != 0 {
		t.Errorf("expected zero TX in observe-only mode, got %d", len(sent))
	}
}

func TestHandleChannelMsgReplied(t *testing.T) {
	cfg := config.Default()
	cfg.Bridge.Mode = "mock"
	cfg.ObserveOnly = false
	r, _ := NewRunner(cfg)
	mockTr := r.transport.(*transport.MockTransport)
	r.sleepFunc = func(d time.Duration) {} // no-op jitter for test speed
	ev := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		ChannelName: "#ping",
		Sender:      "user1",
		Text:        "ping",
	}
	r.handleChannelMsg(ev)
	sent := mockTr.Sent()
	if len(sent) != 1 {
		t.Errorf("expected 1 TX, got %d", len(sent))
	}
	if sent[0].Text == "" {
		t.Error("TX text is empty")
	}
}
