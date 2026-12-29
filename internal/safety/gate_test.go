package safety

import (
	"strconv"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

var t0 = time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

func liveCfg() config.Config {
	cfg := config.Default()
	cfg.ObserveOnly = false
	return cfg
}

func pingEv(sender, text, hash string) protocol.InboundEvent {
	return protocol.InboundEvent{Type: protocol.EventChannelMsg, ChannelName: "#ping", Sender: sender, Text: text, PacketHash: hash}
}

func fixedClock(now *time.Time) func() time.Time { return func() time.Time { return *now } }

func want(t *testing.T, g *Gate, ev protocol.InboundEvent, expected string) {
	t.Helper()
	if got := g.Evaluate(ev); got != expected {
		t.Fatalf("Evaluate(%+v) = %s, want %s", ev, got, expected)
	}
}

func TestGate_DefaultIsObserveOnly(t *testing.T) {
	now := t0
	g := NewGate(config.Default(), fixedClock(&now))
	want(t, g, pingEv("Alice", "ping", "h1"), protocol.DecisionDryRun)
}

func TestGate_TopLevelObserveOnlyFalseReplies(t *testing.T) {
	now := t0
	g := NewGate(liveCfg(), fixedClock(&now))
	want(t, g, pingEv("Alice", "ping", "h1"), protocol.DecisionReplied)
}

func TestGate_AllowedChannelsEnforced(t *testing.T) {
	now := t0
	g := NewGate(liveCfg(), fixedClock(&now))
	ev := pingEv("Alice", "ping", "h1")
	ev.ChannelName = "#general"
	want(t, g, ev, protocol.DecisionIgnored)
	ev.ChannelName = " #PING "
	want(t, g, ev, protocol.DecisionReplied)
}

func TestGate_SelfIgnoreViaConfigBotName(t *testing.T) {
	now := t0
	cfg := liveCfg()
	cfg.BotName = "NHPing"
	cfg.BotPubKey = "ABC123"
	g := NewGate(cfg, fixedClock(&now))
	want(t, g, pingEv("nhping", "ping", "h1"), protocol.DecisionSuppressedLoop)
	ev := pingEv("Other", "ping", "h2")
	ev.SenderPubKey = "abc123"
	want(t, g, ev, protocol.DecisionSuppressedLoop)
}

func TestGate_SelfIgnoreViaEventBotName(t *testing.T) {
	now := t0
	g := NewGate(liveCfg(), fixedClock(&now))
	ev := pingEv("Bot", "ping", "h1")
	ev.BotName = "Bot"
	want(t, g, ev, protocol.DecisionSuppressedLoop)
}

func TestGate_AntiLoopMarkers(t *testing.T) {
	for _, m := range antiLoopMarkers {
		t.Run(m, func(t *testing.T) {
			now := t0
			g := NewGate(liveCfg(), fixedClock(&now))
			want(t, g, pingEv("Alice", "ping "+m, "h1"), protocol.DecisionSuppressedLoop)
		})
	}
}

func TestGate_TriggerMatchingIsExactNotProse(t *testing.T) {
	for _, text := range []string{"ping", "PING", "Ping?", "ping!", "test", "radio check", "!ping"} {
		now := t0
		g := NewGate(liveCfg(), fixedClock(&now))
		want(t, g, pingEv("Alice", text, "h"), protocol.DecisionReplied)
	}
	for _, text := range []string{"let us ping later", "hello world", "", "pinging", "can you test this please for me now ok"} {
		now := t0
		g := NewGate(liveCfg(), fixedClock(&now))
		want(t, g, pingEv("Alice", text, "h"), protocol.DecisionIgnored)
	}
}

func TestGate_NonChannelMsgIgnored(t *testing.T) {
	now := t0
	g := NewGate(liveCfg(), fixedClock(&now))
	ev := pingEv("Alice", "ping", "h")
	ev.Type = protocol.EventRXLogData
	want(t, g, ev, protocol.DecisionIgnored)
}

func TestGate_MaxResponseHops(t *testing.T) {
	now := t0
	cfg := liveCfg()
	g := NewGate(cfg, fixedClock(&now))
	ev := pingEv("Alice", "ping", "h")
	ev.PathLen = cfg.Safety.MaxResponseHops + 1
	want(t, g, ev, protocol.DecisionIgnored)
}

func TestGate_DedupSenderAndChannelCooldowns(t *testing.T) {
	now := t0
	g := NewGate(liveCfg(), fixedClock(&now))
	want(t, g, pingEv("Alice", "ping", "h1"), protocol.DecisionReplied)
	want(t, g, pingEv("Alice", "ping", "h1"), protocol.DecisionSuppressedCooldown)  // dedup
	want(t, g, pingEv("Alice", "ping?", "h2"), protocol.DecisionSuppressedCooldown) // sender cooldown
	want(t, g, pingEv("Bob", "ping", "h3"), protocol.DecisionSuppressedCooldown)    // channel spacing
	now = t0.Add(16 * time.Second)
	want(t, g, pingEv("Bob", "ping", "h4"), protocol.DecisionReplied)
	now = t0.Add(61 * time.Second)
	want(t, g, pingEv("Alice", "ping", "h5"), protocol.DecisionReplied)
}

func TestGate_RollingTxCaps(t *testing.T) {
	now := t0
	cfg := liveCfg()
	cfg.Safety.MaxTXPer10Min = 3
	g := NewGate(cfg, fixedClock(&now))
	for i := 0; i < 3; i++ {
		now = t0.Add(time.Duration(i) * 61 * time.Second)
		want(t, g, pingEv("U"+strconv.Itoa(i), "ping", "h"+strconv.Itoa(i)), protocol.DecisionReplied)
	}
	now = t0.Add(4 * 61 * time.Second)
	want(t, g, pingEv("UX", "ping", "hx"), protocol.DecisionSuppressedCooldown)
	now = t0.Add(20 * time.Minute)
	want(t, g, pingEv("UY", "ping", "hy"), protocol.DecisionReplied)
}

func TestGate_HourlyTxCap(t *testing.T) {
	now := t0
	cfg := liveCfg()
	cfg.Safety.MaxTXPer10Min = 100
	cfg.Safety.MaxTXPerHour = 2
	g := NewGate(cfg, fixedClock(&now))
	want(t, g, pingEv("A", "ping", "h1"), protocol.DecisionReplied)
	now = t0.Add(61 * time.Second)
	want(t, g, pingEv("B", "ping", "h2"), protocol.DecisionReplied)
	now = t0.Add(122 * time.Second)
	want(t, g, pingEv("C", "ping", "h3"), protocol.DecisionSuppressedCooldown)
}

func TestGate_EvaluateWithReason(t *testing.T) {
	now := t0
	cfg := liveCfg()
	cfg.BotName = "NHPing"
	cfg.Safety.MaxTXPer10Min = 2
	g := NewGate(cfg, fixedClock(&now))

	wantReason := func(ev protocol.InboundEvent, expDec, expReason string) {
		t.Helper()
		dec, reason := g.EvaluateWithReason(ev)
		if dec != expDec || reason != expReason {
			t.Fatalf("EvaluateWithReason(%+v) = (%q, %q), want (%q, %q)", ev, dec, reason, expDec, expReason)
		}
	}

	nonCh := pingEv("Alice", "ping", "h0")
	nonCh.ChannelName = "#hungary"
	wantReason(nonCh, protocol.DecisionIgnored, "monitor_only")

	wantReason(pingEv("nhping", "ping", "h1"), protocol.DecisionSuppressedLoop, "self_message")
	wantReason(pingEv("Alice", "pong", "h2"), protocol.DecisionSuppressedLoop, "loop_marker")
	wantReason(pingEv("Alice", "hello there", "h3"), protocol.DecisionIgnored, "not_trigger")

	far := pingEv("Alice", "ping", "h4")
	far.PathLen = 7
	wantReason(far, protocol.DecisionIgnored, "hops_exceeded_7>6")

	wantReason(pingEv("Alice", "ping", "h5"), protocol.DecisionReplied, "")
	wantReason(pingEv("Alice", "ping", "h5"), protocol.DecisionSuppressedCooldown, "dedup_window")
	wantReason(pingEv("Alice", "ping", "h6"), protocol.DecisionSuppressedCooldown, "sender_cooldown")
	wantReason(pingEv("Bob", "ping", "h7"), protocol.DecisionSuppressedCooldown, "channel_spacing")

	now = t0.Add(16 * time.Second)
	wantReason(pingEv("Bob", "ping", "h8"), protocol.DecisionReplied, "")
	now = t0.Add(32 * time.Second)
	wantReason(pingEv("Carol", "ping", "h9"), protocol.DecisionSuppressedCooldown, "tx_cap_reached")

	obsCfg := config.Default()
	gObs := NewGate(obsCfg, fixedClock(&now))
	dec, reason := gObs.EvaluateWithReason(pingEv("Dave", "ping", "h10"))
	if dec != protocol.DecisionDryRun || reason != "observe_only" {
		t.Fatalf("observe mode = (%q, %q), want (%q, %q)", dec, reason, protocol.DecisionDryRun, "observe_only")
	}
}
