package storage

import (
	"strings"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// IsPingEvent returns true if the event is a ping-related message.
func IsPingEvent(ev protocol.RecordedEvent) bool {
	eventType := strings.ToLower(ev.Event.Type)
	if strings.Contains(eventType, "ping") {
		return true
	}
	text := strings.ToLower(ev.Event.Text)
	if strings.Contains(text, "ping") || strings.Contains(text, "!ping") {
		return true
	}
	return false
}

// ShouldLogChannel returns true if the event should be logged based on channel filters.
func ShouldLogChannel(ev protocol.InboundEvent, logRXRaw, logAdverts, logOtherChannels bool) bool {
	switch ev.Type {
	case protocol.EventRXLogData:
		return logRXRaw
	case protocol.EventAdvert:
		return logAdverts
	default:
		return logOtherChannels
	}
}
