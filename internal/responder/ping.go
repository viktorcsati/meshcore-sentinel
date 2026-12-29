package responder

import (
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// DefaultReplyTemplate is the default ASCII reply format for ping responses.
const DefaultReplyTemplate = "Pong @{sender} | {hops}h {path} | SNR {snr}dB RSSI {rssi}"

// PingConfig controls the ping handler behavior.
type PingConfig struct {
	MaxReplyBytes int      // Maximum reply length in bytes (default 135).
	MaxSenderLen  int      // Maximum sender name length after sanitization (default 14).
	Triggers      []string // Exact short triggers (INV-3), never substring-matched.
	MaxTriggerLen int      // Maximum trimmed trigger text length (default 32).
	ReplyTemplate string   // Template supporting {sender},{hops},{path},{snr},{rssi},{channel},{bot},{text}.
}

// DefaultPingConfig returns a safe default configuration for the ping handler.
func DefaultPingConfig() PingConfig {
	return PingConfig{
		MaxReplyBytes: 135,
		MaxSenderLen:  14,
		Triggers:      []string{"ping", "ping?", "!ping", "test", "test?", "echo", "check", "radio check"},
		MaxTriggerLen: 32,
		ReplyTemplate: DefaultReplyTemplate,
	}
}

// PingHandler responds to ping triggers with deterministic ASCII pong messages.
type PingHandler struct {
	mu  sync.RWMutex
	cfg PingConfig
}

// NewPingHandler creates a ping handler, filling in defaults for zero-valued fields.
func NewPingHandler(cfg PingConfig) *PingHandler {
	def := DefaultPingConfig()
	if len(cfg.Triggers) == 0 {
		cfg.Triggers = def.Triggers
	}
	if cfg.MaxTriggerLen <= 0 {
		cfg.MaxTriggerLen = def.MaxTriggerLen
	}
	if strings.TrimSpace(cfg.ReplyTemplate) == "" {
		cfg.ReplyTemplate = def.ReplyTemplate
	}
	return &PingHandler{cfg: cfg}
}

// UpdateConfig updates the ping handler configuration safely at runtime.
func (h *PingHandler) UpdateConfig(cfg PingConfig) {
	def := DefaultPingConfig()
	if len(cfg.Triggers) == 0 {
		cfg.Triggers = def.Triggers
	} else {
		cfg.Triggers = append([]string(nil), cfg.Triggers...)
	}
	if cfg.MaxTriggerLen <= 0 {
		cfg.MaxTriggerLen = def.MaxTriggerLen
	}
	if strings.TrimSpace(cfg.ReplyTemplate) == "" {
		cfg.ReplyTemplate = def.ReplyTemplate
	}
	h.mu.Lock()
	h.cfg = cfg
	h.mu.Unlock()
}

// Name returns the handler identifier for registry dispatch.
func (h *PingHandler) Name() string { return "ping" }

func (h *PingHandler) matches(text string) bool {
	h.mu.RLock()
	cfg := h.cfg
	h.mu.RUnlock()
	return matchesConfig(text, cfg)
}

func matchesConfig(text string, cfg PingConfig) bool {
	t := strings.TrimSpace(text)
	if t == "" || len(t) > cfg.MaxTriggerLen {
		return false
	}
	stripped := strings.TrimSpace(strings.TrimRight(t, "?!."))
	for _, trig := range cfg.Triggers {
		tr := strings.TrimSpace(trig)
		if strings.EqualFold(t, tr) || (stripped != "" && strings.EqualFold(stripped, strings.TrimRight(tr, "?!."))) {
			return true
		}
	}
	return false
}

// Handle generates a pong reply when the message text is exactly one of the configured triggers.
func (h *PingHandler) Handle(ctx Context) (Reply, bool) {
	h.mu.RLock()
	cfg := h.cfg
	h.mu.RUnlock()
	if !matchesConfig(ctx.Event.Text, cfg) {
		return Reply{}, false
	}
	sender := protocol.SanitizeASCII(ctx.Event.Sender, cfg.MaxSenderLen)
	tmpl := strings.TrimSpace(cfg.ReplyTemplate)
	if tmpl == "" {
		tmpl = DefaultReplyTemplate
	}
	origin := strings.TrimSpace(ctx.Origin)
	if origin == "" {
		if ctx.Hops == 0 {
			origin = "direct"
		} else {
			origin = "unknown"
		}
	}
	replacer := strings.NewReplacer(
		"{sender}", sender,
		"{hops}", strconv.Itoa(ctx.Hops),
		"{path}", formatPath(ctx.Hops, ctx.PathHashes),
		"{snr}", strconv.FormatFloat(ctx.SNR, 'f', 1, 64),
		"{rssi}", strconv.Itoa(ctx.RSSI),
		"{channel}", protocol.SanitizeASCII(ctx.Event.ChannelName, 32),
		"{bot}", protocol.SanitizeASCII(ctx.BotName, 32),
		"{text}", protocol.SanitizeASCII(ctx.Event.Text, cfg.MaxTriggerLen),
		"{origin}", protocol.SanitizeASCII(origin, 40),
	)
	rendered := protocol.SanitizeASCII(replacer.Replace(tmpl), 0)
	return Reply{
		ChannelIdx:  ctx.Event.ChannelIdx,
		Text:        enforceByteLimit(rendered, cfg.MaxReplyBytes),
		HandlerName: "ping",
	}, true
}

// hop2B normalizes a hop hash to a lowercase 2-byte (4 hex char) prefix.
func hop2B(h string) string {
	h = strings.Map(func(r rune) rune {
		if r > unicode.MaxASCII || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, h)
	if len(h) > 4 {
		h = h[:4]
	}
	return h
}

// formatPath: 0 hops -> direct, 1-5 -> all joined by '>', 6+ -> first>..>last3.
func formatPath(hops int, hashes []string) string {
	if hops == 0 || len(hashes) == 0 {
		return "direct"
	}
	norm := make([]string, 0, len(hashes))
	for _, h := range hashes {
		norm = append(norm, hop2B(h))
	}
	if hops <= 5 && len(norm) >= hops {
		return strings.Join(norm[:hops], ">")
	}
	if len(norm) < 4 {
		return strings.Join(norm, ">")
	}
	return norm[0] + ">..>" + strings.Join(norm[len(norm)-3:], ">")
}

// enforceByteLimit shortens the reply to maxBytes without ever indexing on a missing delimiter.
func enforceByteLimit(text string, maxBytes int) string {
	if maxBytes <= 0 || len(text) <= maxBytes {
		return text
	}
	if parts := strings.SplitN(text, " | ", 3); len(parts) == 3 {
		suffix := " | ... | " + parts[2]
		if short := parts[0] + suffix; len(short) <= maxBytes {
			return short
		}
		const prefix = "Pong @"
		if avail := maxBytes - len(prefix) - len(suffix); avail > 0 {
			sender := strings.TrimPrefix(parts[0], prefix)
			if len(sender) > avail {
				sender = sender[:avail]
			}
			return prefix + sender + suffix
		}
	}
	return text[:maxBytes]
}
