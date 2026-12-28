package responder

import (
	"strconv"
	"strings"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// PingConfig controls the #ping handler behavior.
type PingConfig struct {
	MaxReplyBytes int // Maximum reply length in bytes (default 135).
	MaxSenderLen  int // Maximum sender name length after sanitization (default 14).
}

// DefaultPingConfig returns a safe default configuration for the ping handler.
func DefaultPingConfig() PingConfig {
	return PingConfig{
		MaxReplyBytes: 135,
		MaxSenderLen:  14,
	}
}

// PingHandler responds to #ping triggers with deterministic ASCII pong messages.
type PingHandler struct {
	cfg PingConfig
}

// NewPingHandler creates a ping handler with the given configuration.
func NewPingHandler(cfg PingConfig) *PingHandler {
	return &PingHandler{cfg: cfg}
}

// Name returns the handler identifier for registry dispatch.
func (h *PingHandler) Name() string {
	return "ping"
}

// Handle processes inbound events and generates a pong reply if triggered.
// Returns false if the event does not contain '#ping' trigger.
func (h *PingHandler) Handle(ctx Context) (Reply, bool) {
	// Check for ping trigger in event text.
	if !strings.Contains(ctx.Event.Text, "#ping") {
		return Reply{}, false
	}

	// Sanitize sender name to ensure pure ASCII and enforce length limit.
	sender := protocol.SanitizeASCII(ctx.Event.Sender, h.cfg.MaxSenderLen)

	// Format hop count and path information.
	hopStr := formatPath(ctx.Hops, ctx.PathHashes)

	// Format SNR with one decimal place using strconv.FormatFloat.
	snrStr := formatSNR(ctx.SNR)

	// Assemble the reply message.
	replyText := "Pong @" + sender + " | " + strconv.Itoa(ctx.Hops) + "h " + hopStr + " | SNR " + snrStr + "dB RSSI " + strconv.Itoa(ctx.RSSI)

	// Enforce byte limit by progressively truncating components.
	replyText = enforceByteLimit(replyText, h.cfg.MaxReplyBytes)

	return Reply{
		ChannelIdx:  ctx.Event.ChannelIdx,
		Text:        replyText,
		HandlerName: "ping",
	}, true
}

// formatPath generates a human-readable path representation based on hop count.
// 0 hops → 'direct', 1-5 hops → join all with '>', 6+ hops → first + '..' + last3 joined with '>'.
func formatPath(hops int, hashes []string) string {
	if hops == 0 || len(hashes) == 0 {
		return "direct"
	}

	if hops <= 5 && len(hashes) >= hops {
		return strings.Join(hashes[:hops], ">")
	}

	// For 6+ hops, show first > .. > last3.
	if len(hashes) < 4 {
		return strings.Join(hashes, ">")
	}

	first := hashes[0]
	lastThree := hashes[len(hashes)-3:]
	return first + ">" + ".." + ">" + strings.Join(lastThree, ">")
}

// formatSNR formats a float64 SNR value with one decimal place.
func formatSNR(snr float64) string {
	return strconv.FormatFloat(snr, 'f', 1, 64)
}

// enforceByteLimit ensures the reply text does not exceed maxBytes.
// Progressively truncates: drop path detail first, then sender.
func enforceByteLimit(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}

	// Try dropping path detail (everything between second '|' and third '|').
	parts := strings.SplitN(text, " | ", 3)
	if len(parts) == 3 {
		shortened := parts[0] + " | ..." + parts[2]
		if len(shortened) <= maxBytes {
			return shortened
		}
	}

	// If still too long, truncate sender to fit.
	// Format: Pong @<sender> | ... | SNR <snr>dB RSSI <rssi>
	prefix := "Pong @"
	suffix := " | ..." + parts[2]
	availableForSender := maxBytes - len(prefix) - len(suffix)
	if availableForSender > 0 {
		truncatedSender := text[len(prefix):strings.Index(text, ">")]
		if len(truncatedSender) > availableForSender {
			truncatedSender = truncatedSender[:availableForSender]
		}
		return prefix + truncatedSender + suffix
	}

	// Last resort: hard truncate.
	return text[:maxBytes]
}
