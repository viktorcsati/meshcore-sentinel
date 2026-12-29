package static

import (
	"io/fs"
	"strings"
	"testing"
)

func TestFSContainsIndexHTML(t *testing.T) {
	data, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("expected index.html in embedded FS, got error: %v", err)
	}
	content := string(data)
	if len(content) == 0 {
		t.Fatal("index.html is empty")
	}
	if !strings.Contains(content, "<!DOCTYPE html>") {
		t.Error("missing DOCTYPE declaration")
	}
	if !strings.Contains(content, "</html>") {
		t.Error("missing closing </html> tag")
	}
}

func TestFSHasDarkModeStyling(t *testing.T) {
	data, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("failed to read index.html: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "background:") || !strings.Contains(content, "#1a1a2e") {
		t.Error("missing dark-mode background color")
	}
}

func TestFSHasSemanticSections(t *testing.T) {
	data, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("failed to read index.html: %v", err)
	}
	content := string(data)
	required := []string{
		"<header>",
		"id=\"status\"",
		"id=\"event-date\"",
		"<table",
		"id=\"summary\"",
	}
	for _, tag := range required {
		if !strings.Contains(content, tag) {
			t.Errorf("missing semantic section: %s", tag)
		}
	}
}

func TestFSLineCount(t *testing.T) {
	data, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("failed to read index.html: %v", err)
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) >= 250 {
		t.Errorf("expected <250 lines, got %d", len(lines))
	}
}

func TestFSWalk(t *testing.T) {
	found := false
	err := fs.WalkDir(FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "index.html" {
			found = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir failed: %v", err)
	}
	if !found {
		t.Error("index.html not found via WalkDir")
	}
}

func TestDashboardNoInnerHTML(t *testing.T) {
	data, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("failed to read index.html: %v", err)
	}
	content := string(data)
	if strings.Contains(content, "innerHTML") {
		t.Error("dashboard must not use innerHTML — all dynamic data must be rendered via textContent or createElement")
	}
}

func TestDashboardHasRequiredElements(t *testing.T) {
	data, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("failed to read index.html: %v", err)
	}
	content := string(data)
	requiredIDs := []string{
		"id=\"radio-connected\"",
		"id=\"mode-display\"",
		"id=\"capture-mode\"",
		"id=\"storage-stats\"",
		"id=\"auto-refresh\"",
		"id=\"event-date\"",
		"id=\"filter-channel\"",
		"id=\"filter-decision\"",
		"id=\"filter-search\"",
		"id=\"event-body\"",
		"id=\"summary-content\"",
		"id=\"token-input\"",
	}
	for _, id := range requiredIDs {
		if !strings.Contains(content, id) {
			t.Errorf("missing required element: %s", id)
		}
	}

	requiredAPIRefs := []string{
		"/api/health",
		"/api/dates",
		"/api/events/",
		"/api/summaries/latest.json",
		"/api/bundle/latest.tar.gz",
	}
	for _, ref := range requiredAPIRefs {
		if !strings.Contains(content, ref) {
			t.Errorf("missing API endpoint reference: %s", ref)
		}
	}

	if !strings.Contains(content, "sessionStorage") {
		t.Error("dashboard must use sessionStorage for bearer token storage")
	}
	if !strings.Contains(content, "textContent") {
		t.Error("dashboard must use textContent for safe DOM rendering")
	}
}
