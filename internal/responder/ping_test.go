package responder

import (
	"strings"
	"testing"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestPingHandler_NoMatch(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	ctx := Context{Event: protocol.InboundEvent{Text: "hello world"}}
	reply, ok := h.Handle(ctx)
	if ok {
		t.Fatalf("expected no match for text without #ping, got reply: %+v", reply)
	}
}

func TestPingHandler_DirectHop(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	ctx := Context{
		Event: protocol.InboundEvent{Text: "#ping test", ChannelIdx: 1, Sender: "Alice"},
		Hops:  0,
		SNR:   5.2,
		RSSI:  -80,
	}
	reply, ok := h.Handle(ctx)
	if !ok {
		t.Fatal("expected match for #ping trigger")
	}
	if reply.ChannelIdx != 1 {
		t.Fatalf("expected ChannelIdx=1, got %d", reply.ChannelIdx)
	}
	if reply.HandlerName != "ping" {
		t.Fatalf("expected HandlerName=ping, got %s", reply.HandlerName)
	}
	expected := "Pong @Alice | 0h direct | SNR 5.2dB RSSI -80"
	if reply.Text != expected {
		t.Fatalf("expected %q, got %q", expected, reply.Text)
	}
}

func TestPingHandler_SmallHops(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	ctx := Context{
		Event:      protocol.InboundEvent{Text: "#ping", ChannelIdx: 0, Sender: "Bob"},
		Hops:       3,
		PathHashes: []string{"aa", "bb", "cc", "dd"},
		SNR:        -10.5,
		RSSI:       -95,
	}
	reply, ok := h.Handle(ctx)
	if !ok {
		t.Fatal("expected match")
	}
	expected := "Pong @Bob | 3h aa>bb>cc | SNR -10.5dB RSSI -95"
	if reply.Text != expected {
		t.Fatalf("expected %q, got %q", expected, reply.Text)
	}
}

func TestPingHandler_LargeHops(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	hashes := []string{"h1", "h2", "h3", "h4", "h5", "h6", "h7"}
	ctx := Context{
		Event:      protocol.InboundEvent{Text: "#ping", ChannelIdx: 0, Sender: "Carol"},
		Hops:       7,
		PathHashes: hashes,
		SNR:        3.0,
		RSSI:       -60,
	}
	reply, ok := h.Handle(ctx)
	if !ok {
		t.Fatal("expected match")
	}
	expected := "Pong @Carol | 7h h1>..>h5>h6>h7 | SNR 3.0dB RSSI -60"
	if reply.Text != expected {
		t.Fatalf("expected %q, got %q", expected, reply.Text)
	}
}

func TestPingHandler_SenderTruncation(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	ctx := Context{
		Event: protocol.InboundEvent{Text: "#ping", ChannelIdx: 0, Sender: "VeryLongSenderName"},
		Hops:  0,
		SNR:   1.0,
		RSSI:  -50,
	}
	reply, ok := h.Handle(ctx)
	if !ok {
		t.Fatal("expected match")
	}
	// Sender should be truncated to MaxSenderLen (14) ASCII chars.
	parts := strings.SplitN(reply.Text, " | ", 3)
	senderPart := parts[0] // "Pong @<sender>"
	if len(senderPart) > len("Pong @")+DefaultPingConfig().MaxSenderLen {
		t.Fatalf("sender not truncated: %q (len=%d)", senderPart, len(senderPart))
	}
}

func TestPingHandler_ByteLimit(t *testing.T) {
	cfg := PingConfig{MaxReplyBytes: 30, MaxSenderLen: 14}
	h := NewPingHandler(cfg)
	ctx := Context{
		Event:      protocol.InboundEvent{Text: "#ping", ChannelIdx: 0, Sender: "Alice"},
		Hops:       7,
		PathHashes: []string{"aaaa", "bbbb", "cccc", "dddd", "eeee", "ffff", "gggg"},
		SNR:        12.34567,
		RSSI:       -99,
	}
	reply, ok := h.Handle(ctx)
	if !ok {
		t.Fatal("expected match")
	}
	if len(reply.Text) > cfg.MaxReplyBytes {
		t.Fatalf("reply exceeds byte limit: len=%d max=%d text=%q", len(reply.Text), cfg.MaxReplyBytes, reply.Text)
	}
}

func TestPingHandler_PureASCII(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	ctx := Context{
		Event:      protocol.InboundEvent{Text: "#ping", ChannelIdx: 0, Sender: "Ünïcödé"},
		Hops:       2,
		PathHashes: []string{"x1", "x2"},
		SNR:        -7.8,
		RSSI:       -100,
	}
	reply, ok := h.Handle(ctx)
	if !ok {
		t.Fatal("expected match")
	}
	for i, b := range []byte(reply.Text) {
		if b > 127 {
			t.Fatalf("non-ASCII byte %d at position %d in %q", b, i, reply.Text)
		}
	}
}

func TestPingHandler_Name(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	if h.Name() != "ping" {
		t.Fatalf("expected Name()='ping', got %q", h.Name())
	}
}
