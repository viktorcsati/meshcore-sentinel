package safety

import (
	"strconv"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// newTestGate creates a gate with ObserveOnly=false and injectable clock.
func newTestGate(t *testing.T, now time.Time) (*Gate, *time.Time) {
	t.Helper()
	cfg := config.Default().Safety
	cfg.ObserveOnly = false // Live mode for testing
	cfg.Triggers = []string{"#ping"}
	clock := func() time.Time { return now }
	return NewGate(cfg, clock), &now
}

func TestGate_SelfIgnore(t *testing.T) {
	gate, _ := newTestGate(t, time.Now())
	event := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Bot", BotName: "Bot", Text: "#ping"}
	if got := gate.Evaluate(event); got != protocol.DecisionSuppressedLoop {
		t.Errorf("self-ignore by name: got %s, want suppressed_loop", got)
	}
}

func TestGate_AntiLoopMarkers(t *testing.T) {
	markers := []string{"pong", "ack", "snr", "rssi", "dbm", "hops", "direct", "|", "->", ">", "@"}
	for _, m := range markers {
		t.Run(m, func(t *testing.T) {
			gate, _ := newTestGate(t, time.Now())
			event := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "#ping " + m}
			if got := gate.Evaluate(event); got != protocol.DecisionSuppressedLoop {
				t.Errorf("marker %q: got %s, want suppressed_loop", m, got)
			}
		})
	}
}

func TestGate_ObserveOnlyDryRun(t *testing.T) {
	cfg := config.Default().Safety
	cfg.ObserveOnly = true
	cfg.Triggers = []string{"#ping"}
	gate := NewGate(cfg, nil)
	event := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "#ping"}
	if got := gate.Evaluate(event); got != protocol.DecisionDryRun {
		t.Errorf("observe-only: got %s, want dry_run", got)
	}
}

func TestGate_TriggerPassesAllChecks(t *testing.T) {
	gate, _ := newTestGate(t, time.Now())
	event := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", ChannelName: "#general", Text: "#ping"}
	if got := gate.Evaluate(event); got != protocol.DecisionReplied {
		t.Errorf("trigger pass: got %s, want replied", got)
	}
}

func TestGate_DedupBlocksDuplicate(t *testing.T) {
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	gate, _ := newTestGate(t, now)
	event := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "#ping", PacketHash: "h1"}
	if got := gate.Evaluate(event); got != protocol.DecisionReplied {
		t.Fatalf("first eval: got %s, want replied", got)
	}
	if got := gate.Evaluate(event); got != protocol.DecisionSuppressedCooldown {
		t.Errorf("dedup: got %s, want suppressed_cooldown", got)
	}
}

func TestGate_SenderCooldown(t *testing.T) {
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	gate, clockPtr := newTestGate(t, now)
	e1 := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "#ping", PacketHash: "h1"}
	if got := gate.Evaluate(e1); got != protocol.DecisionReplied {
		t.Fatalf("first eval: got %s, want replied", got)
	}
	e2 := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "#ping", PacketHash: "h2"}
	if got := gate.Evaluate(e2); got != protocol.DecisionSuppressedCooldown {
		t.Errorf("sender cooldown: got %s, want suppressed_cooldown", got)
	}
	*clockPtr = now.Add(61 * time.Second)
	e3 := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "#ping", PacketHash: "h3"}
	if got := gate.Evaluate(e3); got != protocol.DecisionReplied {
		t.Errorf("after cooldown: got %s, want replied", got)
	}
}

func TestGate_ChannelSpacing(t *testing.T) {
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	gate, clockPtr := newTestGate(t, now)
	e1 := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", ChannelName: "#chan", Text: "#ping", PacketHash: "h1"}
	if got := gate.Evaluate(e1); got != protocol.DecisionReplied {
		t.Fatalf("first eval: got %s, want replied", got)
	}
	e2 := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Bob", ChannelName: "#chan", Text: "#ping", PacketHash: "h2"}
	if got := gate.Evaluate(e2); got != protocol.DecisionSuppressedCooldown {
		t.Errorf("channel spacing: got %s, want suppressed_cooldown", got)
	}
	*clockPtr = now.Add(16 * time.Second)
	e3 := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Bob", ChannelName: "#chan", Text: "#ping", PacketHash: "h3"}
	if got := gate.Evaluate(e3); got != protocol.DecisionReplied {
		t.Errorf("after spacing: got %s, want replied", got)
	}
}

func TestGate_RateCapPer10Min(t *testing.T) {
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	gate, _ := newTestGate(t, now)
	cfg := config.Default().Safety
	cfg.ObserveOnly = false
	cfg.Triggers = []string{"#ping"}
	cfg.MaxTXPer10Min = 3
	gate = NewGate(cfg, func() time.Time { return now })

	for i := 0; i < cfg.MaxTXPer10Min; i++ {
		e := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "U" + strconv.Itoa(i), ChannelName: "#c" + strconv.Itoa(i), Text: "#ping", PacketHash: "h" + strconv.Itoa(i)}
		if got := gate.Evaluate(e); got != protocol.DecisionReplied {
			t.Fatalf("eval %d: got %s, want replied", i, got)
		}
	}
	eExtra := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "UX", ChannelName: "#cx", Text: "#ping", PacketHash: "hx"}
	if got := gate.Evaluate(eExtra); got != protocol.DecisionSuppressedCooldown {
		t.Errorf("rate cap 10min: got %s, want suppressed_cooldown", got)
	}
}

func TestGate_RateCapPerHour(t *testing.T) {
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	cfg := config.Default().Safety
	cfg.ObserveOnly = false
	cfg.Triggers = []string{"#ping"}
	cfg.MaxTXPerHour = 5
	gate := NewGate(cfg, func() time.Time { return now })

	for i := 0; i < cfg.MaxTXPerHour; i++ {
		e := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "U" + strconv.Itoa(i), ChannelName: "#c" + strconv.Itoa(i), Text: "#ping", PacketHash: "h" + strconv.Itoa(i)}
		if got := gate.Evaluate(e); got != protocol.DecisionReplied {
			t.Fatalf("eval %d: got %s, want replied", i, got)
		}
	}
	eExtra := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "UX", ChannelName: "#cx", Text: "#ping", PacketHash: "hx"}
	if got := gate.Evaluate(eExtra); got != protocol.DecisionSuppressedCooldown {
		t.Errorf("rate cap hour: got %s, want suppressed_cooldown", got)
	}
}

func TestGate_MaxResponseHopsCutoff(t *testing.T) {
	gate, _ := newTestGate(t, time.Now())
	event := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "#ping", PathLen: 10}
	if got := gate.Evaluate(event); got != protocol.DecisionIgnored {
		t.Errorf("hop cutoff: got %s, want ignored", got)
	}
}
