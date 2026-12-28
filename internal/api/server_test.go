package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// mockProviderForServer is a minimal test double for StatusProvider.
type mockProviderForServer struct{}

func (m *mockProviderForServer) Health() map[string]interface{} {
	return map[string]interface{}{"status": "ok"}
}

func (m *mockProviderForServer) StorageStats() map[string]interface{} {
	return map[string]interface{}{"files": 0}
}

func (m *mockProviderForServer) SummariesDir() string { return "/tmp/summaries" }
func (m *mockProviderForServer) EventsDir() string    { return "/tmp/events" }

// TestNewMux_RoutesRegistered verifies that NewMux returns a non-nil mux.
func TestNewMux_RoutesRegistered(t *testing.T) {
	srv := NewServer(&mockProviderForServer{}, "")
	mux := srv.NewMux()
	if mux == nil {
		t.Fatal("NewMux returned nil")
	}
}

// TestHealth_NoAuth verifies /api/health is accessible without a bearer token.
func TestHealth_NoAuth(t *testing.T) {
	srv := NewServer(&mockProviderForServer{}, "secret123")
	ts := httptest.NewServer(srv.NewMux())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for /api/health without auth, got %d", resp.StatusCode)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode health response: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("expected status 'ok', got %v", body["status"])
	}
}

// TestProtectedRoutes_RequireAuth verifies that protected routes return 401 without a token.
func TestProtectedRoutes_RequireAuth(t *testing.T) {
	srv := NewServer(&mockProviderForServer{}, "secret123")
	ts := httptest.NewServer(srv.NewMux())
	defer ts.Close()

	protectedPaths := []string{
		"/api/summaries",
		"/api/summaries/latest.json",
		"/api/events/2024-01-01.jsonl",
		"/api/bundle/latest.tar.gz",
	}

	for _, path := range protectedPaths {
		t.Run(path, func(t *testing.T) {
			resp, err := http.Get(ts.URL + path)
			if err != nil {
				t.Fatalf("GET %s failed: %v", path, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("expected 401 for %s without auth, got %d", path, resp.StatusCode)
			}
		})
	}
}

// TestProtectedRoutes_ValidToken verifies that protected routes accept a valid bearer token.
func TestProtectedRoutes_ValidToken(t *testing.T) {
	srv := NewServer(&mockProviderForServer{}, "secret123")
	ts := httptest.NewServer(srv.NewMux())
	defer ts.Close()

	req, _ := http.NewRequest("GET", ts.URL+"/api/summaries", nil)
	req.Header.Set("Authorization", "Bearer secret123")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/summaries with token failed: %v", err)
	}
	defer resp.Body.Close()

	// Should not be 401; may be 200 or 500 depending on filesystem, but auth passed.
	if resp.StatusCode == http.StatusUnauthorized {
		t.Error("expected non-401 status with valid token")
	}
}

// TestUnknownPath_404 verifies that unregistered paths return 404.
func TestUnknownPath_404(t *testing.T) {
	srv := NewServer(&mockProviderForServer{}, "")
	ts := httptest.NewServer(srv.NewMux())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/nonexistent")
	if err != nil {
		t.Fatalf("GET /api/nonexistent failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 for unknown path, got %d", resp.StatusCode)
	}
}

// TestStart_ReturnsErrorOnInvalidAddr verifies Start returns an error for bad addresses.
func TestStart_ReturnsErrorOnInvalidAddr(t *testing.T) {
	srv := NewServer(&mockProviderForServer{}, "")
	err := srv.Start("invalid:addr:::")
	if err == nil {
		t.Error("expected error from Start with invalid address")
	}
}
