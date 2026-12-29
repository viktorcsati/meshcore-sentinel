package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// mockStatusProvider is a local test double for StatusProvider.
type mockStatusProvider struct {
	eventsDir    string
	summariesDir string
}

func (m *mockStatusProvider) Health() map[string]interface{} {
	return map[string]interface{}{"status": "ok", "observe_only": true, "radio_connected": false, "capture_mode": "all"}
}
func (m *mockStatusProvider) StorageStats() map[string]interface{} {
	return map[string]interface{}{"files": 0}
}
func (m *mockStatusProvider) SummariesDir() string { return m.summariesDir }
func (m *mockStatusProvider) EventsDir() string    { return m.eventsDir }

// newTestServer creates a Server with mock provider and httptest.Server for testing.
func newTestServer(t *testing.T, token string) (*httptest.Server, *mockStatusProvider) {
	t.Helper()
	events := t.TempDir()
	summaries := t.TempDir()
	provider := &mockStatusProvider{eventsDir: events, summariesDir: summaries}
	srv := NewServer(provider, token)
	ts := httptest.NewServer(srv.NewMux())
	t.Cleanup(ts.Close)
	return ts, provider
}

func TestDashboardIndex(t *testing.T) {
	ts, _ := newTestServer(t, "")
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct == "" || len(ct) < 9 { // text/html...
		t.Errorf("expected text/html content type, got %q", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if len(body) == 0 {
		t.Error("expected non-empty body")
	}
}

func TestDatesEndpoint(t *testing.T) {
	ts, provider := newTestServer(t, "")
	os.WriteFile(filepath.Join(provider.eventsDir, "2024-01-01.jsonl"), []byte("{}\n"), 0644)
	os.WriteFile(filepath.Join(provider.eventsDir, "2024-01-02.jsonl.gz"), []byte(""), 0644)

	resp, err := http.Get(ts.URL + "/api/dates")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var dates []string
	json.NewDecoder(resp.Body).Decode(&dates)
	if len(dates) != 2 || dates[0] != "2024-01-02" || dates[1] != "2024-01-01" {
		t.Errorf("expected [2024-01-02, 2024-01-01], got %v", dates)
	}
}

func TestDatesAuthRequired(t *testing.T) {
	ts, _ := newTestServer(t, "secret")
	resp, err := http.Get(ts.URL + "/api/dates")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
}

func TestDatesWithValidToken(t *testing.T) {
	ts, provider := newTestServer(t, "secret")
	os.WriteFile(filepath.Join(provider.eventsDir, "2024-01-01.jsonl"), []byte("{}\n"), 0644)

	req, _ := http.NewRequest("GET", ts.URL+"/api/dates", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
	var dates []string
	json.NewDecoder(resp.Body).Decode(&dates)
	if len(dates) != 1 || dates[0] != "2024-01-01" {
		t.Errorf("expected [2024-01-01], got %v", dates)
	}
}

func TestExistingRoutesNoRegression(t *testing.T) {
	ts, provider := newTestServer(t, "")

	// /api/health
	resp, _ := http.Get(ts.URL + "/api/health")
	if resp.StatusCode != 200 {
		t.Errorf("health: expected 200, got %d", resp.StatusCode)
	}
	var h map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&h)
	resp.Body.Close()
	if h["status"] == nil {
		t.Error("health missing status field")
	}

	// /api/summaries
	os.WriteFile(filepath.Join(provider.summariesDir, "2024-01-01.summary.json"), []byte("{}"), 0644)
	resp, _ = http.Get(ts.URL + "/api/summaries")
	if resp.StatusCode != 200 {
		t.Errorf("summaries: expected 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// /api/events/{date}.jsonl
	os.WriteFile(filepath.Join(provider.eventsDir, "2024-01-03.jsonl"), []byte(`{"type":"msg"}`+"\n"), 0644)
	resp, _ = http.Get(ts.URL + "/api/events/2024-01-03.jsonl")
	if resp.StatusCode != 200 {
		t.Errorf("events: expected 200, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if len(body) == 0 {
		t.Error("events: empty body")
	}

	// /api/bundle/latest.tar.gz
	resp, _ = http.Get(ts.URL + "/api/bundle/latest.tar.gz")
	if resp.StatusCode != 200 {
		t.Errorf("bundle: expected 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}
