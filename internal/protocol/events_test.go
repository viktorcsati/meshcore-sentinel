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

func TestSanitizeASCIINormalizesWhitespace(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{"tab becomes space", "hello\tworld", 20, "hello world"},
		{"newline becomes space", "hello\nworld", 20, "hello world"},
		{"carriage return becomes space", "hello\rworld", 20, "hello world"},
		{"multiple whitespace collapses", "a \t\n\r b", 20, "a b"},
		{"leading/trailing whitespace trimmed", "  hello  ", 20, "hello"},
		{"tab-only between words", "foo\tbar\tbaz", 30, "foo bar baz"},
		{"newline-separated words", "line1\nline2\r\nline3", 30, "line1 line2 line3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeASCII(tt.input, tt.maxLen)
			if got != tt.want {
				t.Errorf("SanitizeASCII(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.want)
			}
		})
	}
}

func TestSanitizeASCIITruncation(t *testing.T) {
	got := SanitizeASCII("Hello World Foo Bar", 11)
	if got != "Hello World" {
		t.Errorf("truncation: got %q, want %q", got, "Hello World")
	}
	got = SanitizeASCII("abcdefghij", 5)
	if got != "abcde" {
		t.Errorf("exact truncation: got %q, want %q", got, "abcde")
	}
}

func TestSanitizeASCIIPureOutput(t *testing.T) {
	input := "Café ☕ ñoño 你好 🚀\ttest\nend"
	got := SanitizeASCII(input, 100)
	for i := 0; i < len(got); i++ {
		if got[i] > 127 {
			t.Errorf("non-ASCII byte at position %d: %d", i, got[i])
		}
	}
}
