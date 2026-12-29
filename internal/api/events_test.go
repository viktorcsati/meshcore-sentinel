package api

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

type mockLiveProvider struct {
	mockProviderForEvents
	bufDates  []string
	bufEvents map[string][]string
}

func (m *mockLiveProvider) BufferedDates() []string {
	return m.bufDates
}

func (m *mockLiveProvider) BufferedEventsForDate(date string) []string {
	return m.bufEvents[date]
}

func TestHandleDatesAndEvents_MergesLiveBufferWithDisk(t *testing.T) {
	tmpDir := t.TempDir()
	diskDate := "2026-12-28"
	memOnlyDate := "2026-12-29"

	if err := os.WriteFile(filepath.Join(tmpDir, diskDate+".jsonl"), []byte(`{"recorded_at":"2026-12-28T23:00:00Z","event":{"type":"status","status":"connected"}}`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	provider := &mockLiveProvider{
		mockProviderForEvents: mockProviderForEvents{eventsDir: tmpDir},
		bufDates:              []string{memOnlyDate, diskDate},
		bufEvents: map[string][]string{
			diskDate:    {`{"recorded_at":"2026-12-28T23:59:00Z","event":{"type":"channel_msg","text":"from-ram"}}`},
			memOnlyDate: {`{"recorded_at":"2026-12-29T00:01:00Z","event":{"type":"channel_msg","text":"live-only"}}`},
		},
	}
	server := NewServer(provider, "")
	mux := server.NewMux()

	// /api/dates should include both dates descending.
	reqDates := httptest.NewRequest("GET", "/api/dates", nil)
	recDates := httptest.NewRecorder()
	mux.ServeHTTP(recDates, reqDates)
	if recDates.Code != http.StatusOK {
		t.Fatalf("dates status=%d", recDates.Code)
	}
	var dates []string
	if err := json.NewDecoder(recDates.Body).Decode(&dates); err != nil {
		t.Fatalf("decode dates: %v", err)
	}
	if len(dates) != 2 || dates[0] != memOnlyDate || dates[1] != diskDate {
		t.Fatalf("expected [%s %s], got %v", memOnlyDate, diskDate, dates)
	}

	// Disk + buffer merge for 2026-12-28.
	reqMerged := httptest.NewRequest("GET", "/api/events/"+diskDate+".jsonl", nil)
	recMerged := httptest.NewRecorder()
	mux.ServeHTTP(recMerged, reqMerged)
	if recMerged.Code != http.StatusOK {
		t.Fatalf("merged events status=%d", recMerged.Code)
	}
	mergedBody := recMerged.Body.String()
	if !strings.Contains(mergedBody, `"status":"connected"`) || !strings.Contains(mergedBody, `"from-ram"`) {
		t.Fatalf("expected both disk and RAM lines, got:\n%s", mergedBody)
	}

	// Buffer-only date 2026-12-29 (no file on disk).
	reqMem := httptest.NewRequest("GET", "/api/events/"+memOnlyDate+".jsonl", nil)
	recMem := httptest.NewRecorder()
	mux.ServeHTTP(recMem, reqMem)
	if recMem.Code != http.StatusOK {
		t.Fatalf("mem-only events status=%d", recMem.Code)
	}
	if !strings.Contains(recMem.Body.String(), `"live-only"`) {
		t.Fatalf("expected live-only event, got %q", recMem.Body.String())
	}
}
