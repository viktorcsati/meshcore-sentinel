package safety

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

var antiLoopMarkers = []string{"pong", "ack", "snr", "rssi", "dbm", "hops", "direct", "|", "->", ">", "@"}

// Gate enforces INV-2 (observe-only), INV-3 (allowlist/trigger/anti-loop) and INV-5 (rate limits).
type Gate struct {
	cfg             config.SafetyConfig
	allowedChannels []string
	observeOnly     bool
	botName         string
	botPubKey       string
	clock           func() time.Time
	mu              sync.Mutex
	dedup           map[string]time.Time
	senders         map[string]time.Time
	channels        map[string]time.Time
	txLog           []time.Time
}

// NewGate creates a safety gate from the full config with an injectable clock for deterministic tests.
func NewGate(cfg config.Config, clock func() time.Time) *Gate {
	if clock == nil {
		clock = time.Now
	}
	allowed := cfg.AllowedChannels
	if len(allowed) == 0 {
		allowed = []string{"#ping"}
	}
	return &Gate{
		cfg:             cfg.Safety,
		allowedChannels: allowed,
		observeOnly:     cfg.ObserveOnly,
		botName:         cfg.BotName,
		botPubKey:       cfg.BotPubKey,
		clock:           clock,
		dedup:           make(map[string]time.Time),
		senders:         make(map[string]time.Time),
		channels:        make(map[string]time.Time),
	}
}

func sameID(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && strings.EqualFold(a, b)
}

func (g *Gate) channelAllowed(name string) bool {
	for _, c := range g.allowedChannels {
		if sameID(c, name) {
			return true
		}
	}
	return false
}

func (g *Gate) isSelf(ev protocol.InboundEvent) bool {
	return sameID(ev.Sender, ev.BotName) || sameID(ev.Sender, g.botName) ||
		sameID(ev.SenderPubKey, ev.BotPubKey) || sameID(ev.SenderPubKey, g.botPubKey)
}

func hasLoopMarker(text string) bool {
	low := strings.ToLower(text)
	for _, m := range antiLoopMarkers {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// MatchTrigger reports whether text is exactly a configured trigger (case-insensitive, optional trailing ?!.).
func MatchTrigger(text string, triggers []string, maxLen int) bool {
	t := strings.TrimSpace(text)
	if t == "" || (maxLen > 0 && len(t) > maxLen) {
		return false
	}
	stripped := strings.TrimSpace(strings.TrimRight(t, "?!."))
	for _, trig := range triggers {
		tr := strings.TrimSpace(trig)
		if strings.EqualFold(t, tr) || (stripped != "" && strings.EqualFold(stripped, strings.TrimRight(tr, "?!."))) {
			return true
		}
	}
	return false
}

// IsChannelAllowed reports whether the named channel is in the auto-reply allowlist.
func (g *Gate) IsChannelAllowed(name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.channelAllowed(name)
}

// Evaluate applies the ordered safety checks and returns a decision string.
func (g *Gate) Evaluate(event protocol.InboundEvent) string {
	decision, _ := g.EvaluateWithReason(event)
	return decision
}

// EvaluateWithReason applies the ordered safety checks and returns (decision, suppressReason).
func (g *Gate) EvaluateWithReason(event protocol.InboundEvent) (string, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.clock()

	if event.Type != protocol.EventChannelMsg {
		return protocol.DecisionIgnored, "non_channel_event"
	}
	if !g.channelAllowed(event.ChannelName) {
		return protocol.DecisionIgnored, "monitor_only"
	}
	if g.isSelf(event) {
		return protocol.DecisionSuppressedLoop, "self_message"
	}
	if hasLoopMarker(event.Text) {
		return protocol.DecisionSuppressedLoop, "loop_marker"
	}
	if !MatchTrigger(event.Text, g.cfg.Triggers, g.cfg.MaxTriggerLen) {
		return protocol.DecisionIgnored, "not_trigger"
	}
	if event.PathLen > g.cfg.MaxResponseHops {
		return protocol.DecisionIgnored, fmt.Sprintf("hops_exceeded_%d>%d", event.PathLen, g.cfg.MaxResponseHops)
	}

	dedupKey := event.PacketHash
	if dedupKey == "" {
		dedupKey = event.ChannelName + "|" + event.Sender + "|" + event.Text
	}
	senderKey := event.Sender + "|" + event.SenderPubKey
	channelKey := event.ChannelName
	if g.recent(g.dedup, dedupKey, now, g.cfg.DedupWindowSec) {
		return protocol.DecisionSuppressedCooldown, "dedup_window"
	}
	if g.recent(g.senders, senderKey, now, g.cfg.SenderCooldownSec) {
		return protocol.DecisionSuppressedCooldown, "sender_cooldown"
	}
	if g.recent(g.channels, channelKey, now, g.cfg.ChannelSpacingSec) {
		return protocol.DecisionSuppressedCooldown, "channel_spacing"
	}
	if g.overTxCaps(now) {
		return protocol.DecisionSuppressedCooldown, "tx_cap_reached"
	}

	g.dedup[dedupKey] = now
	g.senders[senderKey] = now
	g.channels[channelKey] = now
	g.txLog = append(g.txLog, now)

	if g.observeOnly {
		return protocol.DecisionDryRun, "observe_only"
	}
	return protocol.DecisionReplied, ""
}

func (g *Gate) recent(m map[string]time.Time, key string, now time.Time, windowSec int) bool {
	last, ok := m[key]
	return ok && now.Sub(last) < time.Duration(windowSec)*time.Second
}

func (g *Gate) overTxCaps(now time.Time) bool {
	cutoffHour := now.Add(-time.Hour)
	cutoff10 := now.Add(-10 * time.Minute)
	kept := g.txLog[:0]
	n10, nHour := 0, 0
	for _, t := range g.txLog {
		if !t.After(cutoffHour) {
			continue
		}
		kept = append(kept, t)
		nHour++
		if t.After(cutoff10) {
			n10++
		}
	}
	g.txLog = kept
	return n10 >= g.cfg.MaxTXPer10Min || nHour >= g.cfg.MaxTXPerHour
}

// SetBotIdentity updates the bot's own name and public key at runtime (e.g. from self_info).
func (g *Gate) SetBotIdentity(name, pubKey string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if n := strings.TrimSpace(name); n != "" {
		g.botName = n
	}
	if pk := strings.TrimSpace(pubKey); pk != "" {
		g.botPubKey = pk
	}
}

// UpdateConfig updates mutable safety and auto-reply settings at runtime.
func (g *Gate) UpdateConfig(observeOnly bool, allowedChannels []string, safetyCfg config.SafetyConfig) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.observeOnly = observeOnly
	if len(allowedChannels) > 0 {
		g.allowedChannels = append([]string(nil), allowedChannels...)
	}
	g.cfg = safetyCfg
}
