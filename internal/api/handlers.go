package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// authMiddleware wraps an http.Handler with bearer-token authentication.
// If bearerToken is empty, requests pass through unauthenticated.
func authMiddleware(bearerToken string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bearerToken == "" {
			next.ServeHTTP(w, r)
			return
		}

		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		token := strings.TrimSpace(authHeader[len(prefix):])
		if token != bearerToken {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		next.ServeHTTP(w, r)
	})
}

// writeJSONError sends a JSON error response with the given status code.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// handleHealth returns runtime health and storage statistics as JSON.
// This endpoint is open (no authentication required) per INV-9.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	health := s.provider.Health()
	storage := s.provider.StorageStats()

	response := map[string]interface{}{
		"status":          health["status"],
		"observe_only":    health["observe_only"],
		"radio_connected": health["radio_connected"],
		"capture_mode":    health["capture_mode"],
		"storage":         storage,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}
