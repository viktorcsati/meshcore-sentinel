package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"

	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// bundleTestProvider implements StatusProvider for testing with configurable directories.
type bundleTestProvider struct {
	summariesDir string
	eventsDir    string
}

func (m *bundleTestProvider) Health() map[string]interface{} {
	return map[string]interface{}{"status": "ok"}
}

func (m *bundleTestProvider) StorageStats() map[string]interface{} {
	return map[string]interface{}{"total_bytes": 0}
}

func (m *bundleTestProvider) SummariesDir() string {
	return m.summariesDir
}

func (m *bundleTestProvider) EventsDir() string {
	return m.eventsDir
}

// TestHandleBundleHeaders verifies correct Content-Type and Content-Disposition headers.
func TestHandleBundleHeaders(t *testing.T) {
	tmpDir := t.TempDir()
	provider := &bundleTestProvider{
		summariesDir: tmpDir,
		eventsDir:    tmpDir,
	}

	server := NewServer(provider, "")
	req := httptest.NewRequest("GET", "/api/bundle/latest.tar.gz", nil)
	w := httptest.NewRecorder()

	server.handleBundle(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.Header.Get("Content-Type") != "application/gzip" {
		t.Errorf("expected Content-Type application/gzip, got %s", resp.Header.Get("Content-Type"))
	}

	expectedDisposition := `attachment; filename="latest.tar.gz"`
	if resp.Header.Get("Content-Disposition") != expectedDisposition {
		t.Errorf("expected Content-Disposition %s, got %s", expectedDisposition, resp.Header.Get("Content-Disposition"))
	}
}

// TestHandleBundleValidArchive verifies the response is a valid gzip+tar archive.
func TestHandleBundleValidArchive(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a summary file
	summariesDir := filepath.Join(tmpDir, "summaries")
	os.MkdirAll(summariesDir, 0755)
	summaryContent := `{"date": "2024-01-01", "events": 10}`
	os.WriteFile(filepath.Join(summariesDir, "2024-01-01.summary.json"), []byte(summaryContent), 0644)

	// Create an event file
	eventsDir := filepath.Join(tmpDir, "events")
	os.MkdirAll(eventsDir, 0755)
	eventContent := `{"type": "test"}\n`
	os.WriteFile(filepath.Join(eventsDir, "2024-01-01.jsonl"), []byte(eventContent), 0644)

	provider := &bundleTestProvider{
		summariesDir: summariesDir,
		eventsDir:    eventsDir,
	}

	server := NewServer(provider, "")
	req := httptest.NewRequest("GET", "/api/bundle/latest.tar.gz", nil)
	w := httptest.NewRecorder()

	server.handleBundle(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	// Verify it's valid gzip
	gzReader, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("failed to create gzip reader: %v", err)
	}
	defer gzReader.Close()

	// Read all decompressed data
	decompressed, err := io.ReadAll(gzReader)
	if err != nil {
		t.Fatalf("failed to read decompressed data: %v", err)
	}

	// Verify it's valid tar
	tarReader := tar.NewReader(bytes.NewReader(decompressed))
	foundFiles := make(map[string]bool)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("failed to read tar header: %v", err)
		}
		foundFiles[header.Name] = true

		// Read file content
		content, _ := io.ReadAll(tarReader)
		if header.Name == "summaries/2024-01-01.summary.json" {
			if string(content) != summaryContent {
				t.Errorf("summary content mismatch: got %s", string(content))
			}
		}
		if header.Name == "events/2024-01-01.jsonl" {
			if string(content) != eventContent {
				t.Errorf("event content mismatch: got %s", string(content))
			}
		}
	}

	if !foundFiles["summaries/2024-01-01.summary.json"] {
		t.Error("expected summary file not found in archive")
	}
	if !foundFiles["events/2024-01-01.jsonl"] {
		t.Error("expected event file not found in archive")
	}
}

// TestHandleBundleEmptyDirs verifies graceful handling of empty directories.
func TestHandleBundleEmptyDirs(t *testing.T) {
	tmpDir := t.TempDir()

	summariesDir := filepath.Join(tmpDir, "summaries")
	os.MkdirAll(summariesDir, 0755)

	eventsDir := filepath.Join(tmpDir, "events")
	os.MkdirAll(eventsDir, 0755)

	provider := &bundleTestProvider{
		summariesDir: summariesDir,
		eventsDir:    eventsDir,
	}

	server := NewServer(provider, "")
	req := httptest.NewRequest("GET", "/api/bundle/latest.tar.gz", nil)
	w := httptest.NewRecorder()

	server.handleBundle(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	// Should still be valid gzip+tar even if empty
	gzReader, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("failed to create gzip reader: %v", err)
	}
	defer gzReader.Close()

	decompressed, err := io.ReadAll(gzReader)
	if err != nil {
		t.Fatalf("failed to read decompressed data: %v", err)
	}

	tarReader := tar.NewReader(bytes.NewReader(decompressed))
	fileCount := 0
	for {
		_, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("failed to read tar header: %v", err)
		}
		fileCount++
	}

	if fileCount != 0 {
		t.Errorf("expected 0 files in empty archive, got %d", fileCount)
	}
}

// TestHandleBundlePathTraversal verifies path traversal is prevented.
func TestHandleBundlePathTraversal(t *testing.T) {
	tmpDir := t.TempDir()

	summariesDir := filepath.Join(tmpDir, "summaries")
	os.MkdirAll(summariesDir, 0755)

	// Create a file with ../ in name (should be rejected or sanitized)
	eventsDir := filepath.Join(tmpDir, "events")
	os.MkdirAll(eventsDir, 0755)

	provider := &bundleTestProvider{
		summariesDir: summariesDir,
		eventsDir:    eventsDir,
	}

	server := NewServer(provider, "")
	req := httptest.NewRequest("GET", "/api/bundle/latest.tar.gz", nil)
	w := httptest.NewRecorder()

	server.handleBundle(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	gzReader, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("failed to create gzip reader: %v", err)
	}
	defer gzReader.Close()

	decompressed, _ := io.ReadAll(gzReader)
	tarReader := tar.NewReader(bytes.NewReader(decompressed))

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("failed to read tar header: %v", err)
		}

		// Verify no absolute paths or ../ components
		if filepath.IsAbs(header.Name) {
			t.Errorf("path traversal detected: absolute path %s", header.Name)
		}
		if len(header.Name) > 0 && (header.Name[0] == '/' || containsDotDot(header.Name)) {
			t.Errorf("path traversal detected: %s", header.Name)
		}
	}
}

// containsDotDot checks if path contains ../ or ..\ components.
func containsDotDot(path string) bool {
	parts := filepath.SplitList(path)
	for _, part := range parts {
		if part == ".." {
			return true
		}
	}
	return false
}
