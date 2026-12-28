package responder

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// Compile-time interface assertion.
var _ Handler = (*PingHandler)(nil)

func TestPingHandler_ZeroHops(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	ctx := Context{
		Event: protocol.InboundEvent{Text: "#ping", ChannelIdx: 1, Sender: "Alice"},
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

func TestPingHandler_ShortPath(t *testing.T) {
	tests := []struct {
		hops     int
		hashes   []string
		expected string
	}{
		{1, []string{"aa"}, "Pong @Bob | 1h aa | SNR -10.5dB RSSI -95"},
		{2, []string{"aa", "bb"}, "Pong @Bob | 2h aa>bb | SNR -10.5dB RSSI -95"},
		{3, []string{"aa", "bb", "cc"}, "Pong @Bob | 3h aa>bb>cc | SNR -10.5dB RSSI -95"},
		{4, []string{"aa", "bb", "cc", "dd"}, "Pong @Bob | 4h aa>bb>cc>dd | SNR -10.5dB RSSI -95"},
		{5, []string{"aa", "bb", "cc", "dd", "ee"}, "Pong @Bob | 5h aa>bb>cc>dd>ee | SNR -10.5dB RSSI -95"},
	}

	h := NewPingHandler(DefaultPingConfig())
	for _, tt := range tests {
		t.Run(strings.Join(tt.hashes, ">"), func(t *testing.T) {
			ctx := Context{
				Event:      protocol.InboundEvent{Text: "#ping", ChannelIdx: 0, Sender: "Bob"},
				Hops:       tt.hops,
				PathHashes: tt.hashes,
				SNR:        -10.5,
				RSSI:       -95,
			}
			reply, ok := h.Handle(ctx)
			if !ok {
				t.Fatal("expected match")
			}
			if reply.Text != tt.expected {
				t.Fatalf("expected %q, got %q", tt.expected, reply.Text)
			}
		})
	}
}

func TestPingHandler_LongPath(t *testing.T) {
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
	parts := strings.SplitN(reply.Text, " | ", 3)
	senderPart := parts[0] // "Pong @<sender>"
	maxLen := DefaultPingConfig().MaxSenderLen
	if len(senderPart) > len("Pong @")+maxLen {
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

func TestPingHandler_ASCIIOnly(t *testing.T) {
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
	if !utf8.ValidString(reply.Text) {
		t.Fatalf("invalid UTF-8: %q", reply.Text)
	}
}

func TestPingHandler_SNR_RSSI_Formatting(t *testing.T) {
	tests := []struct {
		snr      float64
		rssi     int
		expected string
	}{
		{5.2, -80, "SNR 5.2dB RSSI -80"},
		{-10.5, -95, "SNR -10.5dB RSSI -95"},
		{3.0, -60, "SNR 3.0dB RSSI -60"},
		{0.0, 0, "SNR 0.0dB RSSI 0"},
	}

	h := NewPingHandler(DefaultPingConfig())
	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			ctx := Context{
				Event:      protocol.InboundEvent{Text: "#ping", ChannelIdx: 0, Sender: "Test"},
				Hops:       1,
				PathHashes: []string{"aa"},
				SNR:        tt.snr,
				RSSI:       tt.rssi,
			}
			reply, ok := h.Handle(ctx)
			if !ok {
				t.Fatal("expected match")
			}
			if !strings.Contains(reply.Text, tt.expected) {
				t.Fatalf("expected reply to contain %q, got %q", tt.expected, reply.Text)
			}
		})
	}
}

func TestPingHandler_NoMatch(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	ctx := Context{Event: protocol.InboundEvent{Text: "hello world"}}
	reply, ok := h.Handle(ctx)
	if ok {
		t.Fatalf("expected no match for text without #ping, got reply: %+v", reply)
	}
}

func TestPingHandler_Name(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	if h.Name() != "ping" {
		t.Fatalf("expected Name()='ping', got %q", h.Name())
	}
}
