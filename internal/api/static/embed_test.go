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
		"type=\"date\"",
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
	if len(lines) >= 50 {
		t.Errorf("expected <50 lines, got %d", len(lines))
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
