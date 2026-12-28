package safety

import (
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestGateSetBotIdentitySuppressesSelfLoop(t *testing.T) {
	cfg := config.Default()
	cfg.ObserveOnly = false
	fixedNow := time.Date(2026, 12, 28, 21, 0, 0, 0, time.UTC)
	g := NewGate(cfg, func() time.Time { return fixedNow })

	g.SetBotIdentity("DynamicBot", "deadbeef01")

	byName := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		ChannelName: "#ping",
		Sender:      "DynamicBot",
		Text:        "ping",
	}
	if got := g.Evaluate(byName); got != protocol.DecisionSuppressedLoop {
		t.Fatalf("expected %q for matching bot name, got %q", protocol.DecisionSuppressedLoop, got)
	}

	byKey := protocol.InboundEvent{
		Type:         protocol.EventChannelMsg,
		ChannelName:  "#ping",
		Sender:       "SomeoneElse",
		SenderPubKey: "deadbeef01",
		Text:         "ping",
	}
	if got := g.Evaluate(byKey); got != protocol.DecisionSuppressedLoop {
		t.Fatalf("expected %q for matching bot pubkey, got %q", protocol.DecisionSuppressedLoop, got)
	}

	other := protocol.InboundEvent{
		Type:        protocol.EventChannelMsg,
		ChannelName: "#ping",
		Sender:      "Alice",
		Text:        "ping",
	}
	if got := g.Evaluate(other); got != protocol.DecisionReplied {
		t.Fatalf("expected %q for non-self sender, got %q", protocol.DecisionReplied, got)
	}
}
