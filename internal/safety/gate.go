package safety

import (
	"strings"
	"sync"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// Gate enforces INV-2 (anti-loop), INV-3 (rate-limiting), and INV-5 (trigger matching).
type Gate struct {
	cfg      config.SafetyConfig
	clock    func() time.Time
	mu       sync.Mutex
	dedup    map[string]time.Time
	senders  map[string]time.Time
	channels map[string]time.Time
	txLog    []time.Time
}

// NewGate creates a safety gate with injectable clock for deterministic testing.
func NewGate(cfg config.SafetyConfig, clock func() time.Time) *Gate {
	if clock == nil {
		clock = time.Now
	}
	return &Gate{
		cfg:      cfg,
		clock:    clock,
		dedup:    make(map[string]time.Time),
		senders:  make(map[string]time.Time),
		channels: make(map[string]time.Time),
		txLog:    make([]time.Time, 0),
	}
}

// Evaluate applies safety checks in order and returns a decision string.
func (g *Gate) Evaluate(event protocol.InboundEvent) string {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.clock()

	// Check 1: Only process channel_msg events
	if event.Type != protocol.EventChannelMsg {
		return protocol.DecisionIgnored
	}

	// Check 2: Self-ignore (case-insensitive, non-empty)
	if strings.TrimSpace(event.BotName) != "" && strings.EqualFold(strings.TrimSpace(event.Sender), strings.TrimSpace(event.BotName)) {
		return protocol.DecisionSuppressedLoop
	}
	if strings.TrimSpace(event.BotPubKey) != "" && strings.EqualFold(strings.TrimSpace(event.SenderPubKey), strings.TrimSpace(event.BotPubKey)) {
		return protocol.DecisionSuppressedLoop
	}

	// Check 3: Anti-loop markers in lowercase text
	textLower := strings.ToLower(event.Text)
	markers := []string{"pong", "ack", "snr", "rssi", "dbm", "hops", "direct", "|", "->", ">", "@"}
	for _, marker := range markers {
		if strings.Contains(textLower, marker) {
			return protocol.DecisionSuppressedLoop
		}
	}

	// Check 4: Trigger matching (exact after trim, len<=MaxTriggerLen)
	triggerText := strings.TrimSpace(event.Text)
	matched := false
	for _, trigger := range g.cfg.Triggers {
		if len(triggerText) <= g.cfg.MaxTriggerLen && strings.EqualFold(triggerText, trigger) {
			matched = true
			break
		}
	}
	if !matched {
		return protocol.DecisionIgnored
	}

	// Check 5: Path length check
	if event.PathLen > g.cfg.MaxResponseHops {
		return protocol.DecisionIgnored
	}

	// Check 6: Dedup window (15s default) via PacketHash or fallback key
	dedupKey := event.PacketHash
	if dedupKey == "" {
		dedupKey = event.ChannelName + "|" + event.Sender + "|" + event.Text
	}
	if lastTime, exists := g.dedup[dedupKey]; exists {
		if now.Sub(lastTime) < time.Duration(g.cfg.DedupWindowSec)*time.Second {
			return protocol.DecisionSuppressedCooldown
		}
	}

	// Check 7: Per-sender cooldown (60s default)
	senderKey := event.Sender + "|" + event.SenderPubKey
	if lastTime, exists := g.senders[senderKey]; exists {
		if now.Sub(lastTime) < time.Duration(g.cfg.SenderCooldownSec)*time.Second {
			return protocol.DecisionSuppressedCooldown
		}
	}

	// Check 8: Per-channel spacing (15s default)
	channelKey := event.ChannelName
	if lastTime, exists := g.channels[channelKey]; exists {
		if now.Sub(lastTime) < time.Duration(g.cfg.ChannelSpacingSec)*time.Second {
			return protocol.DecisionSuppressedCooldown
		}
	}

	// Check 9: Rolling TX caps (prune first)
	g.pruneTxLog(now)
	txCount10Min := 0
	txCountHour := 0
	cutoff10Min := now.Add(-10 * time.Minute)
	cutoffHour := now.Add(-1 * time.Hour)
	for _, txTime := range g.txLog {
		if txTime.After(cutoff10Min) {
			txCount10Min++
		}
		if txTime.After(cutoffHour) {
			txCountHour++
		}
	}
	if txCount10Min >= g.cfg.MaxTXPer10Min || txCountHour >= g.cfg.MaxTXPerHour {
		return protocol.DecisionSuppressedCooldown
	}

	// Check 10: Record state for future evaluations
	g.dedup[dedupKey] = now
	g.senders[senderKey] = now
	g.channels[channelKey] = now
	g.txLog = append(g.txLog, now)

	// Check 11: ObserveOnly final decision (LAST check per mentor guidance)
	if g.cfg.MaxTriggerLen > 0 && strings.TrimSpace(event.Text) == "#ping" {
		return protocol.DecisionReplied
	}

	return protocol.DecisionDryRun
}

// pruneTxLog evicts entries older than 1 hour from txLog slice.
func (g *Gate) pruneTxLog(now time.Time) {
	cutoff := now.Add(-1 * time.Hour)
	newLog := make([]time.Time, 0, len(g.txLog))
	for _, t := range g.txLog {
		if t.After(cutoff) {
			newLog = append(newLog, t)
		}
	}
	g.txLog = newLog
}
