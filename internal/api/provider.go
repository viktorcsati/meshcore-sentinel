package api

import (
	"errors"
	"net/http"
	"sync"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/repeater"
)

// ErrRadioDisconnected is returned when a TX command is requested without an active radio session.
var ErrRadioDisconnected = errors.New("radio disconnected")

// StatusProvider defines the contract for exposing runtime state to HTTP handlers.
type StatusProvider interface {
	Health() map[string]interface{}
	StorageStats() map[string]interface{}
	SummariesDir() string
	EventsDir() string
}

// ReconnectController is an optional interface implemented by providers that support
// toggling background radio auto-reconnection and triggering immediate reconnects.
type ReconnectController interface {
	AutoReconnect() bool
	SetAutoReconnect(enabled bool)
	TriggerReconnect()
}

// LiveEventsProvider is an optional interface implemented by providers that expose
// in-memory buffered events not yet flushed to disk.
type LiveEventsProvider interface {
	BufferedDates() []string
	BufferedEventsForDate(date string) []string
}

// ChannelsProvider exposes discovered radio channels to the dashboard API.
type ChannelsProvider interface {
	Channels() []protocol.ChannelInfo
}

// SettingsProvider exposes live runtime configuration reading and atomic updates.
type SettingsProvider interface {
	Settings() map[string]interface{}
	UpdateSettings(patch map[string]interface{}) (map[string]interface{}, error)
}

// MessageSender transmits an operator message on a radio channel.
type MessageSender interface {
	SendChannelMessage(channelIdx int, text string) error
}

// NodesProvider exposes resolved known mesh nodes and locations to the API.
type NodesProvider interface {
	Nodes() interface{}
}

// RepeatersProvider exposes monitored solar repeater configs, history, forecasts, and polling triggers.
type RepeatersProvider interface {
	Repeaters() []repeater.Overview
	RepeaterHistory(id string, hours int) (repeater.Overview, []repeater.Sample, error)
	PollRepeater(id string) error
	UpsertRepeater(rc config.RepeaterConfig) (repeater.Overview, error)
	DeleteRepeater(id string) error
}

// Server holds dependencies for the read-only LAN HTTP export API.
type Server struct {
	provider    StatusProvider
	bearerToken string
	mu          sync.Mutex
	httpServer  *http.Server
}

// NewServer creates a new Server with the given provider and bearer token.
func NewServer(provider StatusProvider, bearerToken string) *Server {
	return &Server{
		provider:    provider,
		bearerToken: bearerToken,
	}
}
