package api

import (
	"context"
	"errors"
	"fmt"
	"net"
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
	protected("/api/dates", s.handleDates)
	protected("/api/reconnect", s.handleReconnect)
	protected("/api/channels", s.handleChannels)
	protected("/api/settings", s.handleSettings)
	protected("/api/send", s.handleSend)
	protected("/api/nodes", s.handleNodes)
	protected("/api/repeaters", s.handleRepeaters)
	protected("/api/repeaters/", s.handleRepeaterSubroute)

	// Dashboard — serves embedded static assets at GET / and root asset paths.
	// Registered after API routes so /api/* takes priority in ServeMux.
	mux.Handle("GET /{$}", dashboardHandler())
	mux.Handle("GET /app.css", dashboardHandler())
	mux.Handle("GET /app.js", dashboardHandler())
	mux.Handle("GET /repeater.js", dashboardHandler())
	return mux
}

// NewMux returns a configured *http.ServeMux with all API routes registered.
// This is the public entry point for wiring the server into an http.Server or test harness.
func (s *Server) NewMux() *http.ServeMux {
	return s.setupRoutes()
}

// Serve runs the HTTP API on an existing listener and returns nil on graceful shutdown.
func (s *Server) Serve(ln net.Listener) error {
	srv := &http.Server{
		Handler: s.NewMux(),
	}
	s.mu.Lock()
	s.httpServer = srv
	s.mu.Unlock()

	err := srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Start creates an HTTP server bound to addr and begins listening.
// It blocks until the server shuts down or an error occurs.
// Returns the error from Serve (or nil on graceful shutdown).
func (s *Server) Start(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("API server listening on %s\n", ln.Addr().String())
	return s.Serve(ln)
}

// Shutdown gracefully stops the HTTP server if it has been started.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpServer
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown(ctx)
}
