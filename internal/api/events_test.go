package api

import (
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// mockProviderForEvents is a test double for StatusProvider with configurable events directory.
type mockProviderForEvents struct {
	eventsDir string
}

func (m *mockProviderForEvents) Health() map[string]interface{} {
	return map[string]interface{}{"status": "ok"}
}

func (m *mockProviderForEvents) StorageStats() map[string]interface{} {
	return map[string]interface{}{}
}

func (m *mockProviderForEvents) SummariesDir() string {
	return "/tmp/summaries"
}

func (m *mockProviderForEvents) EventsDir() string {
	return m.eventsDir
}

func TestHandleEvents_ValidPlainFile(t *testing.T) {
	tmpDir := t.TempDir()
	date := "2025-01-15"
	content := `{"type":"test","data":"hello"}\n`
	filename := filepath.Join(tmpDir, date+".jsonl")
	if err := os.WriteFile(filename, []byte(content), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	provider := &mockProviderForEvents{eventsDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/events/"+date+".jsonl", nil)
	rec := httptest.NewRecorder()

	server.handleEvents(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	contentType := rec.Header().Get("Content-Type")
	if contentType != "application/x-ndjson" {
		t.Errorf("expected Content-Type application/x-ndjson, got %q", contentType)
	}

	body := rec.Body.String()
	if body != content {
		t.Errorf("expected body %q, got %q", content, body)
	}
}

func TestHandleEvents_ValidGzFile(t *testing.T) {
	tmpDir := t.TempDir()
	date := "2025-01-14"
	content := `{"type":"test","data":"world"}\n`
	gzFilename := filepath.Join(tmpDir, date+".jsonl.gz")

	f, err := os.Create(gzFilename)
	if err != nil {
		t.Fatalf("failed to create gz file: %v", err)
	}
	gw := gzip.NewWriter(f)
	if _, err := gw.Write([]byte(content)); err != nil {
		t.Fatalf("failed to write gz content: %v", err)
	}
	gw.Close()
	f.Close()

	provider := &mockProviderForEvents{eventsDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/events/"+date+".jsonl", nil)
	rec := httptest.NewRecorder()

	server.handleEvents(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	contentType := rec.Header().Get("Content-Type")
	if contentType != "application/x-ndjson" {
		t.Errorf("expected Content-Type application/x-ndjson, got %q", contentType)
	}

	body := rec.Body.String()
	if body != content {
		t.Errorf("expected decompressed body %q, got %q", content, body)
	}
}

func TestHandleEvents_InvalidDateFormat(t *testing.T) {
	tmpDir := t.TempDir()
	provider := &mockProviderForEvents{eventsDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/events/not-a-date.jsonl", nil)
	rec := httptest.NewRecorder()

	server.handleEvents(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", rec.Code)
	}
}

func TestHandleEvents_PathTraversal(t *testing.T) {
	tmpDir := t.TempDir()
	provider := &mockProviderForEvents{eventsDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/events/../../etc/passwd.jsonl", nil)
	rec := httptest.NewRecorder()

	server.handleEvents(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for path traversal, got %d", rec.Code)
	}
}

func TestHandleEvents_MissingFile(t *testing.T) {
	tmpDir := t.TempDir()
	date := "9999-12-31"
	provider := &mockProviderForEvents{eventsDir: tmpDir}
	server := NewServer(provider, "")

	req := httptest.NewRequest("GET", "/api/events/"+date+".jsonl", nil)
	rec := httptest.NewRecorder()

	server.handleEvents(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rec.Code)
	}
}
