package api

import (
	"net/http"
	"sync"
)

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
