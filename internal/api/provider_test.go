package api

import (
	"testing"
)

// mockProvider is a test double for StatusProvider.
type mockProvider struct {
	eventsDir string
}

func (m *mockProvider) Health() map[string]interface{} {
	return map[string]interface{}{"status": "ok"}
}

func (m *mockProvider) StorageStats() map[string]interface{} {
	return map[string]interface{}{"files": 10}
}

func (m *mockProvider) SummariesDir() string {
	return "/data/summaries"
}

func (m *mockProvider) EventsDir() string {
	if m.eventsDir != "" {
		return m.eventsDir
	}
	return "/data/events"
}

func TestNewServer(t *testing.T) {
	provider := &mockProvider{}
	token := "secret123"

	server := NewServer(provider, token)

	if server == nil {
		t.Fatal("NewServer returned nil")
	}
	if server.provider != provider {
		t.Errorf("expected provider %v, got %v", provider, server.provider)
	}
	if server.bearerToken != token {
		t.Errorf("expected bearerToken %q, got %q", token, server.bearerToken)
	}
}

func TestStatusProviderInterface(t *testing.T) {
	var _ StatusProvider = &mockProvider{}

	p := &mockProvider{}
	if p.Health()["status"] != "ok" {
		t.Error("Health() did not return expected map")
	}
	if p.StorageStats()["files"] != 10 {
		t.Error("StorageStats() did not return expected map")
	}
	if p.SummariesDir() != "/data/summaries" {
		t.Errorf("SummariesDir() = %q, want /data/summaries", p.SummariesDir())
	}
	if p.EventsDir() != "/data/events" {
		t.Errorf("EventsDir() = %q, want /data/events", p.EventsDir())
	}
}
