package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// mockProviderForSummaries is a test double for StatusProvider with configurable summaries directory.
type mockProviderForSummaries struct {
	summariesDir string
}

func (m *mockProviderForSummaries) Health() map[string]interface{} {
	return map[string]interface{}{"status": "ok"}
}

func (m *mockProviderForSummaries) StorageStats() map[string]interface{} {
	return map[string]interface{}{}
}

func (m *mockProviderForSummaries) SummariesDir() string {
	return m.summariesDir
}

func (m *mockProviderForSummaries) EventsDir() string {
	return "/tmp/events"
}

func TestHandleSummariesList_EmptyDir(t *testing.T) {
	tmpDir := t.TempDir()
	provider := &mockProviderForSummaries{summariesDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/summaries", nil)
	rec := httptest.NewRecorder()

	server.handleSummariesList(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	contentType := rec.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", contentType)
	}

	var dates []string
	if err := json.Unmarshal(rec.Body.Bytes(), &dates); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}

	if len(dates) != 0 {
		t.Errorf("expected empty array, got %d items", len(dates))
	}
}

func TestHandleSummariesList_MultipleFiles(t *testing.T) {
	tmpDir := t.TempDir()

	// Create three summary files with different dates
	dates := []string{"2024-01-15", "2024-01-17", "2024-01-16"}
	for _, date := range dates {
		filename := filepath.Join(tmpDir, date+".summary.json")
		content := `{"date": "` + date + `"}`
		if err := os.WriteFile(filename, []byte(content), 0644); err != nil {
			t.Fatalf("failed to create test file: %v", err)
		}
	}

	provider := &mockProviderForSummaries{summariesDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/summaries", nil)
	rec := httptest.NewRecorder()

	server.handleSummariesList(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	var resultDates []string
	if err := json.Unmarshal(rec.Body.Bytes(), &resultDates); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}

	if len(resultDates) != 3 {
		t.Errorf("expected 3 dates, got %d", len(resultDates))
	}

	// Verify descending order
	expected := []string{"2024-01-17", "2024-01-16", "2024-01-15"}
	for i, expectedDate := range expected {
		if i >= len(resultDates) {
			t.Errorf("expected %d dates, got %d", len(expected), len(resultDates))
			break
		}
		if resultDates[i] != expectedDate {
			t.Errorf("expected date at index %d to be %q, got %q", i, expectedDate, resultDates[i])
		}
	}
}

func TestHandleLatestSummary_NoFiles(t *testing.T) {
	tmpDir := t.TempDir()
	provider := &mockProviderForSummaries{summariesDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/summaries/latest.json", nil)
	rec := httptest.NewRecorder()

	server.handleLatestSummary(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rec.Code)
	}

	contentType := rec.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", contentType)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}

	if body["error"] == "" {
		t.Error("expected error message in response")
	}
}

func TestHandleLatestSummary_ReturnsNewestContent(t *testing.T) {
	tmpDir := t.TempDir()

	// Create three summary files with different dates and content
	testData := map[string]string{
		"2024-01-15": `{"date": "2024-01-15", "summary": "oldest"}`,
		"2024-01-17": `{"date": "2024-01-17", "summary": "newest"}`,
		"2024-01-16": `{"date": "2024-01-16", "summary": "middle"}`,
	}

	for date, content := range testData {
		filename := filepath.Join(tmpDir, date+".summary.json")
		if err := os.WriteFile(filename, []byte(content), 0644); err != nil {
			t.Fatalf("failed to create test file: %v", err)
		}
	}

	provider := &mockProviderForSummaries{summariesDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/summaries/latest.json", nil)
	rec := httptest.NewRecorder()

	server.handleLatestSummary(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	contentType := rec.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", contentType)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse JSON response: %v", err)
	}

	if result["date"] != "2024-01-17" {
		t.Errorf("expected date 2024-01-17, got %v", result["date"])
	}

	if result["summary"] != "newest" {
		t.Errorf("expected summary 'newest', got %v", result["summary"])
	}
}
