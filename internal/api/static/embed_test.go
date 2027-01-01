package static

import (
	"io/fs"
	"strings"
	"testing"
)

func readAllEmbedded(t *testing.T) (htmlStr, cssStr, jsStr, combined string) {
	t.Helper()
	h, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	c, err := FS.ReadFile("app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	j, err := FS.ReadFile("app.js")
	if err != nil {
		t.Fatalf("read app.js: %v", err)
	}
	htmlStr, cssStr, jsStr = string(h), string(c), string(j)
	return htmlStr, cssStr, jsStr, htmlStr + "\n" + cssStr + "\n" + jsStr
}

func TestFSContainsStaticAssets(t *testing.T) {
	htmlStr, cssStr, jsStr, _ := readAllEmbedded(t)
	if len(htmlStr) == 0 || len(cssStr) == 0 || len(jsStr) == 0 {
		t.Fatal("expected non-empty index.html, app.css, and app.js")
	}
	if !strings.Contains(htmlStr, "<!DOCTYPE html>") || !strings.Contains(htmlStr, "</html>") {
		t.Error("missing DOCTYPE or closing </html> tag")
	}
}

func TestFSHasDarkModeStyling(t *testing.T) {
	htmlStr, cssStr, _, _ := readAllEmbedded(t)
	if !strings.Contains(htmlStr, "#0e131e") || !strings.Contains(cssStr, "#0e131e") {
		t.Error("missing Stitch dark-mode background color #0e131e")
	}
	if !strings.Contains(cssStr, ".day-divider") {
		t.Error("missing .day-divider styling in app.css")
	}
}

func TestFSHasSemanticSections(t *testing.T) {
	htmlStr, _, _, _ := readAllEmbedded(t)
	required := []string{
		"<header>",
		"id=\"status\"",
		"id=\"event-date\"",
		"<table",
		"id=\"summary\"",
	}
	for _, tag := range required {
		if !strings.Contains(htmlStr, tag) {
			t.Errorf("missing semantic section: %s", tag)
		}
	}
	if strings.Contains(htmlStr, "id=\"chat-date\"") {
		t.Error("channels view must not render a date dropdown (#chat-date); it uses multi-day history with day dividers")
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
	found := map[string]bool{}
	err := fs.WalkDir(FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		found[path] = true
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir failed: %v", err)
	}
	for _, name := range []string{"index.html", "app.css", "app.js"} {
		if !found[name] {
			t.Errorf("%s not found via WalkDir", name)
		}
	}
}

func TestDashboardNoInnerHTML(t *testing.T) {
	htmlStr, _, jsStr, _ := readAllEmbedded(t)
	if strings.Contains(htmlStr, "innerHTML") || strings.Contains(jsStr, "innerHTML") {
		t.Error("dashboard must not use innerHTML — all dynamic data must be rendered via textContent or createElement")
	}
}

func TestDashboardHasRequiredElements(t *testing.T) {
	htmlStr, _, jsStr, _ := readAllEmbedded(t)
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
		"id=\"chat-history-meta\"",
		"id=\"load-older-btn\"",
	}
	for _, id := range requiredIDs {
		if !strings.Contains(htmlStr, id) {
			t.Errorf("missing required element in index.html: %s", id)
		}
	}

	requiredAPIRefs := []string{
		"/api/health",
		"/api/dates",
		"/api/events/",
		"/api/events/recent.jsonl",
		"/api/summaries/latest.json",
		"/api/bundle/latest.tar.gz",
	}
	combined := htmlStr + "\n" + jsStr
	for _, ref := range requiredAPIRefs {
		if !strings.Contains(combined, ref) {
			t.Errorf("missing API endpoint reference: %s", ref)
		}
	}

	for _, marker := range []string{"sessionStorage", "textContent", "day-divider"} {
		if !strings.Contains(jsStr, marker) {
			t.Errorf("app.js missing required marker %q", marker)
		}
	}
}
