package responder

import (
	"strings"
	"testing"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

var _ Handler = (*PingHandler)(nil)

func ctxFor(text, sender string, hops int, hashes []string, snr float64, rssi int) Context {
	return Context{
		Event:      protocol.InboundEvent{Text: text, ChannelIdx: 1, ChannelName: "#ping", Sender: sender},
		Hops:       hops,
		PathHashes: hashes,
		SNR:        snr,
		RSSI:       rssi,
	}
}

func TestPingHandler_ZeroHopsDirect(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	reply, ok := h.Handle(ctxFor("ping", "Alice", 0, nil, 5.2, -80))
	if !ok {
		t.Fatal("expected match for exact ping trigger")
	}
	if want := "Pong @Alice | 0h direct | SNR 5.2dB RSSI -80"; reply.Text != want {
		t.Fatalf("got %q want %q", reply.Text, want)
	}
	if reply.ChannelIdx != 1 || reply.HandlerName != "ping" {
		t.Fatalf("unexpected reply metadata: %+v", reply)
	}
}

func TestPingHandler_RealTriggersMatchProseDoesNot(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	for _, txt := range []string{"ping", "PING", "test?", "radio check", "!ping", " echo "} {
		if _, ok := h.Handle(ctxFor(txt, "A", 0, nil, 1, -50)); !ok {
			t.Errorf("expected trigger %q to match", txt)
		}
	}
	for _, txt := range []string{"let us ping later", "#ping", "hello", "", "please run a radio check on the whole mesh now"} {
		if _, ok := h.Handle(ctxFor(txt, "A", 0, nil, 1, -50)); ok {
			t.Errorf("expected %q NOT to match", txt)
		}
	}
}

func TestPingHandler_PathFormatting2BLowercase(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	reply, _ := h.Handle(ctxFor("ping", "Bob", 3, []string{"AABBCC", "ddeeff", "A1B2"}, -10.5, -95))
	if want := "Pong @Bob | 3h aabb>ddee>a1b2 | SNR -10.5dB RSSI -95"; reply.Text != want {
		t.Fatalf("got %q want %q", reply.Text, want)
	}
	hashes := []string{"a1b2", "c3d4", "e5f6", "0708", "090a", "0b0c", "0d0e"}
	reply, _ = h.Handle(ctxFor("ping", "Carol", 7, hashes, 3.0, -60))
	if want := "Pong @Carol | 7h a1b2>..>090a>0b0c>0d0e | SNR 3.0dB RSSI -60"; reply.Text != want {
		t.Fatalf("got %q want %q", reply.Text, want)
	}
}

func TestPingHandler_TinyByteLimitNeverPanicsOnDirectPath(t *testing.T) {
	for _, limit := range []int{60, 40, 35, 30, 20, 10, 1} {
		h := NewPingHandler(PingConfig{MaxReplyBytes: limit, MaxSenderLen: 14})
		reply, ok := h.Handle(ctxFor("ping", "VeryLongSenderName", 0, nil, 12.34, -99))
		if !ok {
			t.Fatal("expected match")
		}
		if len(reply.Text) > limit {
			t.Fatalf("limit %d exceeded: len=%d %q", limit, len(reply.Text), reply.Text)
		}
		for i := 0; i < len(reply.Text); i++ {
			if reply.Text[i] > 127 {
				t.Fatalf("non-ASCII byte in %q", reply.Text)
			}
		}
	}
}

func TestPingHandler_SenderSanitizedAndTruncated(t *testing.T) {
	h := NewPingHandler(DefaultPingConfig())
	reply, _ := h.Handle(ctxFor("ping", "Ünïcödé-VeryLongSenderName", 0, nil, 1.0, -50))
	for i := 0; i < len(reply.Text); i++ {
		if reply.Text[i] > 127 {
			t.Fatalf("non-ASCII in %q", reply.Text)
		}
	}
	senderPart := strings.SplitN(reply.Text, " | ", 2)[0]
	if len(senderPart) > len("Pong @")+DefaultPingConfig().MaxSenderLen {
		t.Fatalf("sender not truncated: %q", senderPart)
	}
}

func TestPingHandler_Name(t *testing.T) {
	if NewPingHandler(DefaultPingConfig()).Name() != "ping" {
		t.Fatal("expected Name()=ping")
	}
}

func TestPingHandler_CustomReplyTemplate(t *testing.T) {
	cfg := DefaultPingConfig()
	cfg.MaxReplyBytes = 80
	cfg.MaxSenderLen = 6
	cfg.ReplyTemplate = "ACK {sender} via {bot} on {channel}: {hops}h {path} ({snr}dB {rssi}) \U0001f680"
	h := NewPingHandler(cfg)

	ctx := ctxFor("ping", "LongSenderName", 2, []string{"AABB", "CCDD"}, 7.25, -84)
	ctx.BotName = "NHPing"
	reply, ok := h.Handle(ctx)
	if !ok {
		t.Fatal("expected match")
	}
	want := "ACK LongSe via NHPing on #ping: 2h aabb>ccdd (7.2dB -84)"
	if reply.Text != want {
		t.Fatalf("got %q want %q", reply.Text, want)
	}
	for i := 0; i < len(reply.Text); i++ {
		if reply.Text[i] > 127 {
			t.Fatalf("non-ASCII byte in %q", reply.Text)
		}
	}

	// Changing template + clamping to MaxReplyBytes works cleanly.
	cfg.MaxReplyBytes = 25
	h.UpdateConfig(cfg)
	reply2, ok := h.Handle(ctx)
	if !ok || len(reply2.Text) > 25 {
		t.Fatalf("expected <=25 bytes after UpdateConfig, got %d (%q)", len(reply2.Text), reply2.Text)
	}
}
