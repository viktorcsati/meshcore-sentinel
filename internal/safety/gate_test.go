package safety

import (
	"strconv"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestEvaluate_SelfIgnore_BotName(t *testing.T) {
	cfg := config.Default().Safety
	gate := NewGate(cfg, nil)

	event := protocol.InboundEvent{
		Type:    protocol.EventChannelMsg,
		Sender:  "NHPing",
		BotName: "NHPing",
		Text:    "ping",
	}

	result := gate.Evaluate(event)
	if result != protocol.DecisionSuppressedLoop {
		t.Errorf("Expected DecisionSuppressedLoop for self-ignore by BotName, got %s", result)
	}
}

func TestEvaluate_SelfIgnore_BotPubKey(t *testing.T) {
	cfg := config.Default().Safety
	gate := NewGate(cfg, nil)

	event := protocol.InboundEvent{
		Type:         protocol.EventChannelMsg,
		SenderPubKey: "abc123",
		BotPubKey:    "ABC123",
		Text:         "ping",
	}

	result := gate.Evaluate(event)
	if result != protocol.DecisionSuppressedLoop {
		t.Errorf("Expected DecisionSuppressedLoop for self-ignore by BotPubKey, got %s", result)
	}
}

func TestEvaluate_AntiLoopMarkers(t *testing.T) {
	cfg := config.Default().Safety
	gate := NewGate(cfg, nil)

	tests := []struct {
		name string
		text string
	}{
		{"pong marker", "pong"},
		{"ack marker", "ack"},
		{"snr marker", "snr: 5.0"},
		{"rssi marker", "rssi: -120"},
		{"dbm marker", "-95 dbm"},
		{"hops marker", "3 hops"},
		{"direct marker", "direct message"},
		{"pipe marker", "test | data"},
		{"arrow marker", "-> response"},
		{"gt marker", "> quoted"},
		{"at marker", "@user"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := protocol.InboundEvent{
				Type:    protocol.EventChannelMsg,
				Sender:  "Alice",
				Text:    tt.text,
				BotName: "NHPing",
			}

			result := gate.Evaluate(event)
			if result != protocol.DecisionSuppressedLoop {
				t.Errorf("Expected DecisionSuppressedLoop for anti-loop marker '%s', got %s", tt.text, result)
			}
		})
	}
}

func TestEvaluate_NonChannelMsg_Ignored(t *testing.T) {
	cfg := config.Default().Safety
	gate := NewGate(cfg, nil)

	event := protocol.InboundEvent{
		Type: protocol.EventRXLogData,
		Text: "ping",
	}

	result := gate.Evaluate(event)
	if result != protocol.DecisionIgnored {
		t.Errorf("Expected DecisionIgnored for non-channel_msg event, got %s", result)
	}
}

func TestEvaluate_NoTriggerMatch_Ignored(t *testing.T) {
	cfg := config.Default().Safety
	gate := NewGate(cfg, nil)

	event := protocol.InboundEvent{
		Type:    protocol.EventChannelMsg,
		Sender:  "Alice",
		Text:    "hello world",
		BotName: "NHPing",
	}

	result := gate.Evaluate(event)
	if result != protocol.DecisionIgnored {
		t.Errorf("Expected DecisionIgnored when no trigger matches, got %s", result)
	}
}

func TestEvaluate_DedupWindow_Cooldown(t *testing.T) {
	baseTime := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return baseTime }

	cfg := config.Default().Safety
	gate := NewGate(cfg, clock)

	event := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		Sender:     "Alice",
		Text:       "ping",
		PacketHash: "hash123",
		BotName:    "NHPing",
	}

	// First evaluation should pass all checks
	result := gate.Evaluate(event)
	if result != protocol.DecisionDryRun {
		t.Fatalf("Expected DecisionDryRun on first eval, got %s", result)
	}

	// Second evaluation within dedup window should be suppressed
	result = gate.Evaluate(event)
	if result != protocol.DecisionSuppressedCooldown {
		t.Errorf("Expected DecisionSuppressedCooldown for duplicate packet hash, got %s", result)
	}
}

func TestEvaluate_SenderCooldown_Cooldown(t *testing.T) {
	baseTime := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return baseTime }

	cfg := config.Default().Safety
	gate := NewGate(cfg, clock)

	event1 := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		Sender:     "Alice",
		Text:       "ping",
		PacketHash: "hash1",
		BotName:    "NHPing",
	}

	result := gate.Evaluate(event1)
	if result != protocol.DecisionDryRun {
		t.Fatalf("Expected DecisionDryRun on first eval, got %s", result)
	}

	// Same sender within cooldown window
	event2 := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		Sender:     "Alice",
		Text:       "ping?",
		PacketHash: "hash2",
		BotName:    "NHPing",
	}

	result = gate.Evaluate(event2)
	if result != protocol.DecisionSuppressedCooldown {
		t.Errorf("Expected DecisionSuppressedCooldown for same sender within cooldown, got %s", result)
	}
}

func TestEvaluate_ChannelSpacing_Cooldown(t *testing.T) {
	baseTime := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return baseTime }

	cfg := config.Default().Safety
	gate := NewGate(cfg, clock)

	event1 := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		Sender:      "Alice",
		Text:        "ping",
		PacketHash:  "hash1",
		ChannelName: "#general",
		BotName:     "NHPing",
	}

	result := gate.Evaluate(event1)
	if result != protocol.DecisionDryRun {
		t.Fatalf("Expected DecisionDryRun on first eval, got %s", result)
	}

	// Different sender but same channel within spacing window
	event2 := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		Sender:      "Bob",
		Text:        "ping?",
		PacketHash:  "hash2",
		ChannelName: "#general",
		BotName:     "NHPing",
	}

	result = gate.Evaluate(event2)
	if result != protocol.DecisionSuppressedCooldown {
		t.Errorf("Expected DecisionSuppressedCooldown for channel spacing, got %s", result)
	}
}

func TestEvaluate_TXCaps_Cooldown(t *testing.T) {
	baseTime := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return baseTime }

	cfg := config.Default().Safety
	cfg.MaxTXPer10Min = 3 // Set low for testing
	gate := NewGate(cfg, clock)

	// Send multiple messages to hit TX cap (use different senders and channels to avoid other cooldowns)
	for i := 0; i < 3; i++ {
		event := protocol.InboundEvent{
			Type:        protocol.EventChannelMsg,
			Sender:      "User" + strconv.Itoa(i),
			Text:        "ping",
			PacketHash:  "hash" + strconv.Itoa(i),
			ChannelName: "#chan" + strconv.Itoa(i+1), // Different channels
			BotName:     "NHPing",
		}

		result := gate.Evaluate(event)
		if result != protocol.DecisionDryRun {
			t.Fatalf("Expected DecisionDryRun on eval %d, got %s", i+1, result)
		}
	}

	// Fourth message should be suppressed due to TX cap (use new sender and channel)
	event4 := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		Sender:      "UserD",
		Text:        "ping?",
		PacketHash:  "hash3",
		ChannelName: "#chan4",
		BotName:     "NHPing",
	}

	result := gate.Evaluate(event4)
	if result != protocol.DecisionSuppressedCooldown {
		t.Errorf("Expected DecisionSuppressedCooldown when TX caps exceeded, got %s", result)
	}
}

func TestEvaluate_ObserveOnly_DryRun(t *testing.T) {
	cfg := config.Default().Safety
	cfg.ObserveOnly = true // Explicitly set for this test
	gate := NewGate(cfg, nil)

	event := protocol.InboundEvent{
		Type:    protocol.EventChannelMsg,
		Sender:  "Alice",
		Text:    "ping",
		BotName: "NHPing",
	}

	result := gate.Evaluate(event)
	if result != protocol.DecisionDryRun {
		t.Errorf("Expected DecisionDryRun when ObserveOnly=true, got %s", result)
	}
}

func TestEvaluate_PathLenExceeded_Ignored(t *testing.T) {
	cfg := config.Default().Safety
	gate := NewGate(cfg, nil)

	event := protocol.InboundEvent{
		Type:    protocol.EventChannelMsg,
		Sender:  "Alice",
		Text:    "ping",
		PathLen: cfg.MaxResponseHops + 1,
		BotName: "NHPing",
	}

	result := gate.Evaluate(event)
	if result != protocol.DecisionIgnored {
		t.Errorf("Expected DecisionIgnored when PathLen > MaxResponseHops, got %s", result)
	}
}

func TestEvaluate_TriggerMatching_CaseInsensitive(t *testing.T) {
	tests := []string{"PING", "Ping", "pInG"}
	for _, text := range tests {
		t.Run(text, func(t *testing.T) {
			cfg := config.Default().Safety
			gate := NewGate(cfg, nil) // Fresh gate for each subtest

			event := protocol.InboundEvent{
				Type:    protocol.EventChannelMsg,
				Sender:  "Alice",
				Text:    text,
				BotName: "NHPing",
			}

			result := gate.Evaluate(event)
			if result != protocol.DecisionDryRun {
				t.Errorf("Expected DecisionDryRun for trigger '%s', got %s", text, result)
			}
		})
	}
}

func TestEvaluate_DedupFallbackKey(t *testing.T) {
	baseTime := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return baseTime }

	cfg := config.Default().Safety
	gate := NewGate(cfg, clock)

	// Event without PacketHash should use fallback key
	event := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		Sender:      "Alice",
		Text:        "ping",
		ChannelName: "#general",
		BotName:     "NHPing",
	}

	result := gate.Evaluate(event)
	if result != protocol.DecisionDryRun {
		t.Fatalf("Expected DecisionDryRun on first eval, got %s", result)
	}

	// Same event (no PacketHash) should be deduplicated via fallback key
	result = gate.Evaluate(event)
	if result != protocol.DecisionSuppressedCooldown {
		t.Errorf("Expected DecisionSuppressedCooldown for duplicate with fallback key, got %s", result)
	}
}
