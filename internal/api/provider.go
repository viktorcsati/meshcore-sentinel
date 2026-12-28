package api

// StatusProvider defines the contract for exposing runtime state to HTTP handlers.
type StatusProvider interface {
	Health() map[string]interface{}
	StorageStats() map[string]interface{}
	SummariesDir() string
	EventsDir() string
}

// Server holds dependencies for the read-only LAN HTTP export API.
type Server struct {
	provider    StatusProvider
	bearerToken string
}

// NewServer creates a new Server with the given provider and bearer token.
func NewServer(provider StatusProvider, bearerToken string) *Server {
	return &Server{
		provider:    provider,
		bearerToken: bearerToken,
	}
}
