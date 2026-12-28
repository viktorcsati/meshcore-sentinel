package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// mockProviderForHandlers is a test double for StatusProvider with configurable responses.
type mockProviderForHandlers struct {
	healthResp   map[string]interface{}
	storageResp  map[string]interface{}
	summariesDir string
	eventsDir    string
}

func (m *mockProviderForHandlers) Health() map[string]interface{} {
	return m.healthResp
}

func (m *mockProviderForHandlers) StorageStats() map[string]interface{} {
	return m.storageResp
}

func (m *mockProviderForHandlers) SummariesDir() string {
	return m.summariesDir
}

func (m *mockProviderForHandlers) EventsDir() string {
	return m.eventsDir
}

func TestAuthMiddleware_NoToken(t *testing.T) {
	// When bearerToken is empty, requests should pass through unauthenticated.
	nextCalled := false
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})

	middleware := authMiddleware("", nextHandler)
	req := httptest.NewRequest("GET", "/api/test", nil)
	rec := httptest.NewRecorder()

	middleware.ServeHTTP(rec, req)

	if !nextCalled {
		t.Error("expected next handler to be called when bearerToken is empty")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}
}

func TestAuthMiddleware_ValidToken(t *testing.T) {
	// When correct Bearer token is provided, requests should pass through.
	nextCalled := false
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})

	middleware := authMiddleware("secret123", nextHandler)
	req := httptest.NewRequest("GET", "/api/test", nil)
	req.Header.Set("Authorization", "Bearer secret123")
	rec := httptest.NewRecorder()

	middleware.ServeHTTP(rec, req)

	if !nextCalled {
		t.Error("expected next handler to be called with valid token")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}
}

func TestAuthMiddleware_InvalidToken(t *testing.T) {
	// When invalid or missing Authorization header, should return 401 with JSON error.
	nextCalled := false
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	middleware := authMiddleware("secret123", nextHandler)

	tests := []struct {
		name   string
		header string
	}{
		{"missing header", ""},
		{"wrong scheme", "Basic secret123"},
		{"wrong token", "Bearer wrongtoken"},
		{"empty bearer", "Bearer "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nextCalled = false
			req := httptest.NewRequest("GET", "/api/test", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()

			middleware.ServeHTTP(rec, req)

			if nextCalled {
				t.Error("expected next handler NOT to be called with invalid auth")
			}
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("expected status 401, got %d", rec.Code)
			}

			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("failed to parse JSON response: %v", err)
			}
			if body["error"] != "unauthorized" {
				t.Errorf("expected error 'unauthorized', got %q", body["error"])
			}

			contentType := rec.Header().Get("Content-Type")
			if contentType != "application/json" {
				t.Errorf("expected Content-Type application/json, got %q", contentType)
			}
		})
	}
}

func TestHandleHealth(t *testing.T) {
	// Verify handleHealth returns expected JSON structure with 200 status.
	mockProvider := &mockProviderForHandlers{
		healthResp: map[string]interface{}{
			"status":          "ok",
			"observe_only":    true,
			"radio_connected": false,
			"capture_mode":    "all",
		},
		storageResp: map[string]interface{}{
			"files":       42,
			"total_bytes": 1024,
		},
		summariesDir: "/data/summaries",
		eventsDir:    "/data/events",
	}

	server := NewServer(mockProvider, "")
	req := httptest.NewRequest("GET", "/api/health", nil)
	rec := httptest.NewRecorder()

	server.handleHealth(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	contentType := rec.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", contentType)
	}

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}

	// Verify all required keys are present.
	requiredKeys := []string{"status", "observe_only", "radio_connected", "capture_mode", "storage"}
	for _, key := range requiredKeys {
		if _, ok := body[key]; !ok {
			t.Errorf("expected key %q in response, missing", key)
		}
	}

	// Verify values match provider responses.
	if body["status"] != "ok" {
		t.Errorf("expected status 'ok', got %v", body["status"])
	}
	if body["observe_only"] != true {
		t.Errorf("expected observe_only true, got %v", body["observe_only"])
	}
	if body["radio_connected"] != false {
		t.Errorf("expected radio_connected false, got %v", body["radio_connected"])
	}
	if body["capture_mode"] != "all" {
		t.Errorf("expected capture_mode 'all', got %v", body["capture_mode"])
	}

	storage, ok := body["storage"].(map[string]interface{})
	if !ok {
		t.Fatal("expected storage to be a map")
	}
	if storage["files"] != float64(42) { // JSON numbers are float64
		t.Errorf("expected storage.files 42, got %v", storage["files"])
	}
}
