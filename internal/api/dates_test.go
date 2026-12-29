package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// TestExtractDatesFromDir tests the date extraction helper function.
func TestExtractDatesFromDir(t *testing.T) {
	tmpDir := t.TempDir()

	// Create test files with known dates
	testFiles := []string{
		"2024-01-15.jsonl",
		"2024-01-16.jsonl.gz",
		"2024-01-15.jsonl", // duplicate
		"2024-02-01.jsonl",
		"invalid.txt",
		"not-a-date.jsonl",
	}

	for _, fname := range testFiles {
		path := filepath.Join(tmpDir, fname)
		if err := os.WriteFile(path, []byte("test"), 0644); err != nil {
			t.Fatalf("failed to create test file %s: %v", fname, err)
		}
	}

	dates, err := extractDatesFromDir(tmpDir)
	if err != nil {
		t.Fatalf("extractDatesFromDir failed: %v", err)
	}

	expected := []string{"2024-02-01", "2024-01-16", "2024-01-15"}
	if len(dates) != len(expected) {
		t.Fatalf("expected %d dates, got %d: %v", len(expected), len(dates), dates)
	}

	for i, exp := range expected {
		if dates[i] != exp {
			t.Errorf("dates[%d]: expected %s, got %s", i, exp, dates[i])
		}
	}
}

// TestHandleDates tests the HTTP handler for /api/dates.
func TestHandleDates(t *testing.T) {
	tmpDir := t.TempDir()

	// Create test event files
	testFiles := []string{
		"2024-03-10.jsonl",
		"2024-03-11.jsonl.gz",
	}

	for _, fname := range testFiles {
		path := filepath.Join(tmpDir, fname)
		if err := os.WriteFile(path, []byte("test"), 0644); err != nil {
			t.Fatalf("failed to create test file %s: %v", fname, err)
		}
	}

	provider := &mockProvider{eventsDir: tmpDir}
	server := NewServer(provider, "")
	mux := server.NewMux()

	req := httptest.NewRequest("GET", "/api/dates", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var dates []string
	if err := json.Unmarshal(w.Body.Bytes(), &dates); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	expected := []string{"2024-03-11", "2024-03-10"}
	if len(dates) != len(expected) {
		t.Fatalf("expected %d dates, got %d: %v", len(expected), len(dates), dates)
	}

	for i, exp := range expected {
		if dates[i] != exp {
			t.Errorf("dates[%d]: expected %s, got %s", i, exp, dates[i])
		}
	}
}

// TestHandleDates_EmptyDir tests that an empty directory returns an empty array.
func TestHandleDates_EmptyDir(t *testing.T) {
	tmpDir := t.TempDir()

	provider := &mockProvider{eventsDir: tmpDir}
	server := NewServer(provider, "")
	mux := server.NewMux()

	req := httptest.NewRequest("GET", "/api/dates", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var dates []string
	if err := json.Unmarshal(w.Body.Bytes(), &dates); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if len(dates) != 0 {
		t.Errorf("expected empty array, got %d items: %v", len(dates), dates)
	}
}

// TestHandleDates_AuthEnforcement tests that the endpoint requires authentication when bearer token is set.
func TestHandleDates_AuthEnforcement(t *testing.T) {
	tmpDir := t.TempDir()
	bearerToken := "secret-token"

	provider := &mockProvider{eventsDir: tmpDir}
	server := NewServer(provider, bearerToken)
	mux := server.NewMux()

	// Test without token - should get 401
	req := httptest.NewRequest("GET", "/api/dates", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401 without token, got %d", w.Code)
	}

	// Test with correct token - should get 200
	req = httptest.NewRequest("GET", "/api/dates", nil)
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200 with valid token, got %d", w.Code)
	}
}
