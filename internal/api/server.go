package api

import (
	"fmt"
	"net/http"
)

// setupRoutes creates a new ServeMux and registers all API routes.
// The /api/health endpoint is open (no auth). All other routes are wrapped
// with bearer-token authentication via authMiddleware when bearerToken is non-empty.
func (s *Server) setupRoutes() *http.ServeMux {
	mux := http.NewServeMux()

	// Health endpoint — no authentication required per INV-9.
	mux.HandleFunc("/api/health", s.handleHealth)

	// Protected routes — wrapped with auth middleware.
	protected := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, authMiddleware(s.bearerToken, handler))
	}

	protected("/api/summaries", s.handleSummariesList)
	protected("/api/summaries/latest.json", s.handleLatestSummary)
	// Go 1.22 ServeMux requires wildcards to end with '/'. We register the prefix and let handleEvents parse the date.
	protected("/api/events/", s.handleEvents)
	protected("/api/bundle/latest.tar.gz", s.handleBundle)

	return mux
}

// NewMux returns a configured *http.ServeMux with all API routes registered.
// This is the public entry point for wiring the server into an http.Server or test harness.
func (s *Server) NewMux() *http.ServeMux {
	return s.setupRoutes()
}

// Start creates an HTTP server bound to addr and begins listening.
// It blocks until the server shuts down or an error occurs.
// Returns the error from ListenAndServe (or nil on graceful shutdown).
func (s *Server) Start(addr string) error {
	srv := &http.Server{
		Addr:    addr,
		Handler: s.NewMux(),
	}
	fmt.Printf("API server listening on %s\n", addr)
	return srv.ListenAndServe()
}
