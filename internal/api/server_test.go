package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// mockStatusProvider is a test double for StatusProvider with configurable directories.
type mockStatusProvider struct {
	summariesDir string
	eventsDir    string
}

func (m *mockStatusProvider) Health() map[string]interface{} {
	return map[string]interface{}{"status": "ok", "observe_only": true, "radio_connected": false, "capture_mode": "ndjson"}
}
func (m *mockStatusProvider) StorageStats() map[string]interface{} {
	return map[string]interface{}{"files": 0}
}
func (m *mockStatusProvider) SummariesDir() string { return m.summariesDir }
func (m *mockStatusProvider) EventsDir() string    { return m.eventsDir }

// newTestServer creates a Server with mock provider and httptest.Server for testing.
func newTestServer(t *testing.T, token string) (*httptest.Server, *mockStatusProvider) {
	t.Helper()
	summaries := t.TempDir()
	events := t.TempDir()
	provider := &mockStatusProvider{summariesDir: summaries, eventsDir: events}
	srv := NewServer(provider, token)
	ts := httptest.NewServer(srv.NewMux())
	return ts, provider
}

func TestAuthRejects(t *testing.T) {
	ts, _ := newTestServer(t, "secret")
	defer ts.Close()

	tests := []struct{ name, path, auth string }{
		{"missing", "/api/summaries", ""},
		{"wrong", "/api/summaries", "Bearer wrong"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", ts.URL+tt.path, nil)
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != 401 {
				t.Errorf("expected 401, got %d", resp.StatusCode)
			}
		})
	}
}

func TestHealthOpen(t *testing.T) {
	ts, _ := newTestServer(t, "secret")
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode health response: %v", err)
	}
	if body["status"] != "ok" {
		t.Error("missing status:ok")
	}
	if _, ok := body["storage"]; !ok {
		t.Error("missing storage key")
	}
}

func TestSummariesList(t *testing.T) {
	ts, provider := newTestServer(t, "")
	defer ts.Close()

	os.WriteFile(filepath.Join(provider.summariesDir, "2024-01-01.summary.json"), []byte("{}"), 0644)
	os.WriteFile(filepath.Join(provider.summariesDir, "2024-01-02.summary.json"), []byte("{}"), 0644)

	req, _ := http.NewRequest("GET", ts.URL+"/api/summaries", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var dates []string
	json.NewDecoder(resp.Body).Decode(&dates)
	if len(dates) != 2 || dates[0] != "2024-01-02" {
		t.Errorf("expected [2024-01-02, 2024-01-01], got %v", dates)
	}
}

func TestLatestSummary404(t *testing.T) {
	ts, _ := newTestServer(t, "")
	defer ts.Close()

	req, _ := http.NewRequest("GET", ts.URL+"/api/summaries/latest.json", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 404 {
		t.Errorf("expected 404 for empty summaries, got %d", resp.StatusCode)
	}
}

func TestEventsTraversalRejection(t *testing.T) {
	ts, _ := newTestServer(t, "")
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/events/../etc/passwd")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 400 && resp.StatusCode != 404 {
		t.Errorf("expected 400/404 for traversal, got %d", resp.StatusCode)
	}
}

func TestEventsGunzip(t *testing.T) {
	ts, provider := newTestServer(t, "")
	defer ts.Close()

	content := `{"type":"msg","text":"hello"}` + "\n"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	gz.Write([]byte(content))
	gz.Close()
	os.WriteFile(filepath.Join(provider.eventsDir, "2024-01-01.jsonl.gz"), buf.Bytes(), 0644)

	req, _ := http.NewRequest("GET", ts.URL+"/api/events/2024-01-01.jsonl", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if string(body) != content {
		t.Errorf("expected decompressed content, got %q", string(body))
	}
}

func TestBundleTarGz(t *testing.T) {
	ts, provider := newTestServer(t, "")
	defer ts.Close()

	os.WriteFile(filepath.Join(provider.summariesDir, "2024-01-01.summary.json"), []byte(`{"date":"2024-01-01"}`), 0644)
	os.WriteFile(filepath.Join(provider.eventsDir, "2024-01-01.jsonl"), []byte("{}\n"), 0644)

	req, _ := http.NewRequest("GET", ts.URL+"/api/bundle/latest.tar.gz", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	gzReader, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("failed to create gzip reader: %v", err)
	}
	tarReader := tar.NewReader(gzReader)

	found := make(map[string]bool)
	for {
		hdr, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		found[hdr.Name] = true
	}

	if !found["summaries/2024-01-01.summary.json"] || !found["events/2024-01-01.jsonl"] {
		t.Errorf("expected summary and event files in bundle, got %v", found)
	}
}
