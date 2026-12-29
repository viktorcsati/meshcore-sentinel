package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboard_Index(t *testing.T) {
	srv := NewServer(&mockStatusProvider{}, "")
	mux := srv.NewMux()

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/html") {
		t.Errorf("expected Content-Type to contain text/html, got %q", ct)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}
	bodyStr := string(body)

	if !strings.Contains(bodyStr, "<html") {
		t.Error("body missing '<html' marker")
	}
	if !strings.Contains(bodyStr, "MeshCore Sentinel") {
		t.Error("body missing 'MeshCore Sentinel' marker")
	}
}

func TestDashboard_NoRegression(t *testing.T) {
	summaries := t.TempDir()
	events := t.TempDir()
	provider := &mockStatusProvider{summariesDir: summaries, eventsDir: events}
	srv := NewServer(provider, "")
	mux := srv.NewMux()

	// /api/health should still return 200 JSON.
	req := httptest.NewRequest("GET", "/api/health", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("/api/health: expected 200, got %d", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Errorf("/api/health: expected application/json, got %q", ct)
	}

	// /api/summaries should still return 200 JSON (empty list).
	req2 := httptest.NewRequest("GET", "/api/summaries", nil)
	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, req2)

	resp2 := w2.Result()
	defer resp2.Body.Close()

	if resp2.StatusCode != http.StatusOK {
		t.Errorf("/api/summaries: expected 200, got %d", resp2.StatusCode)
	}
	ct2 := resp2.Header.Get("Content-Type")
	if !strings.Contains(ct2, "application/json") {
		t.Errorf("/api/summaries: expected application/json, got %q", ct2)
	}
}
