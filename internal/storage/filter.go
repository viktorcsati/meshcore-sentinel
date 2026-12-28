package storage

import (
	"strings"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// DefaultAllowedChannels is the INV-3 default responder/capture channel allowlist.
var DefaultAllowedChannels = []string{"#ping"}

func channelAllowed(name string, allowed []string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return false
	}
	for _, a := range allowed {
		if strings.EqualFold(n, strings.TrimSpace(a)) {
			return true
		}
	}
	return false
}

// IsPingEvent returns true if the event is ping-related: a ping message, traffic on #ping,
// or any event the safety gate made a reply/suppression decision about.
func IsPingEvent(ev protocol.RecordedEvent) bool {
	if strings.Contains(strings.ToLower(ev.Event.Type), "ping") {
		return true
	}
	if strings.Contains(strings.ToLower(ev.Event.Text), "ping") {
		return true
	}
	if channelAllowed(ev.Event.ChannelName, DefaultAllowedChannels) {
		return true
	}
	switch ev.Decision {
	case protocol.DecisionReplied, protocol.DecisionDryRun, protocol.DecisionSuppressedCooldown, protocol.DecisionSuppressedLoop:
		return true
	}
	return false
}

// ShouldLogChannel applies the default allowlist; see ShouldLogChannelWithAllowed.
func ShouldLogChannel(ev protocol.InboundEvent, logRXRaw, logAdverts, logOtherChannels bool) bool {
	return ShouldLogChannelWithAllowed(ev, DefaultAllowedChannels, logRXRaw, logAdverts, logOtherChannels)
}

// ShouldLogChannelWithAllowed decides capture per event type. Messages on an allowed channel are
// always captured: log_other_channels only governs channels outside the allowlist.
func ShouldLogChannelWithAllowed(ev protocol.InboundEvent, allowed []string, logRXRaw, logAdverts, logOtherChannels bool) bool {
	switch ev.Type {
	case protocol.EventRXLogData:
		return logRXRaw
	case protocol.EventAdvert:
		return logAdverts
	case protocol.EventSelfInfo, protocol.EventStatus:
		return true
	case protocol.EventChannelMsg:
		if channelAllowed(ev.ChannelName, allowed) {
			return true
		}
		return logOtherChannels
	default:
		return logOtherChannels
	}
}
