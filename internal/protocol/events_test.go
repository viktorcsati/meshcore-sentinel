package protocol

import "testing"

func TestDecodeInboundAndEncodeCommand(t *testing.T) {
	raw := []byte(`{"type":"channel_msg","ts":"2026-12-27T20:00:00Z","channel_idx":1,"channel_name":"#ping","sender":"Vook","text":"ping","path_len":2,"snr":4.5,"rssi":-104}`)
	ev, err := DecodeInbound(raw)
	if err != nil {
		t.Fatalf("DecodeInbound failed: %v", err)
	}
	if ev.Type != EventChannelMsg || ev.ChannelName != "#ping" || ev.Sender != "Vook" || ev.PathLen != 2 {
		t.Fatalf("unexpected decoded event: %+v", ev)
	}
	enc, err := EncodeCommand(OutboundCommand{Cmd: CmdSendChannelMsg, ChannelIdx: 1, Text: "Pong @Vook"})
	if err != nil {
		t.Fatalf("EncodeCommand failed: %v", err)
	}
	if string(enc) != `{"cmd":"send_channel_msg","channel_idx":1,"text":"Pong @Vook"}` {
		t.Fatalf("unexpected encoded command: %s", enc)
	}
}

func TestSanitizeASCII(t *testing.T) {
	got := SanitizeASCII("  Vook🚀   🇭🇺  VeryLongNodeName  ", 14)
	if got != "Vook VeryLongN" {
		t.Fatalf("got %q, want %q", got, "Vook VeryLongN")
	}
	if empty := SanitizeASCII("🔥🎉", 10); empty != "" {
		t.Fatalf("expected empty string for emoji-only input, got %q", empty)
	}
}
