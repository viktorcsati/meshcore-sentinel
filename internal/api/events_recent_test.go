package api

import (
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeGzipTestFile(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create gz %s: %v", path, err)
	}
	gw := gzip.NewWriter(f)
	if _, err := gw.Write([]byte(content)); err != nil {
		t.Fatalf("write gz %s: %v", path, err)
	}
	gw.Close()
	f.Close()
}

func TestHandleRecentEvents_MergesAcrossDaysAndRAMChronologically(t *testing.T) {
	tmpDir := t.TempDir()
	dOld := "2026-12-30"
	dMid := "2026-12-31"
	dNew := "2027-01-01"

	writeGzipTestFile(t, filepath.Join(tmpDir, dOld+".jsonl.gz"),
		`{"recorded_at":"2026-12-30T10:00:00Z","event":{"type":"channel_msg","text":"msg-old"}}`+"\n"+
			`{"recorded_at":"2026-12-30T10:01:00Z","event":{"type":"rx_log_data","packet_hash":"aa"}}`+"\n",
	)
	if err := os.WriteFile(filepath.Join(tmpDir, dMid+".jsonl"), []byte(
		`{"recorded_at":"2026-12-31T12:00:00Z","event":{"type":"advert","sender":"N1"}}`+"\n"+
			`{"recorded_at":"2026-12-31T13:00:00Z","event":{"type":"channel_msg","text":"msg-mid"}}`+"\n",
	), 0644); err != nil {
		t.Fatal(err)
	}

	dupMid := `{"recorded_at":"2026-12-31T13:00:00Z","event":{"type":"channel_msg","text":"msg-mid"}}`
	provider := &mockLiveProvider{
		mockProviderForEvents: mockProviderForEvents{eventsDir: tmpDir},
		bufDates:              []string{dNew, dMid},
		bufEvents: map[string][]string{
			dMid: {dupMid},
			dNew: {
				`{"recorded_at":"2027-01-01T06:00:00Z","event":{"type":"channel_msg","text":"msg-new"}}`,
				`{"recorded_at":"2027-01-01T06:05:00Z","event":{"type":"rx_log_data","packet_hash":"bb"}}`,
			},
		},
	}
	srv := NewServer(provider, "")
	mux := srv.NewMux()

	req := httptest.NewRequest("GET", "/api/events/recent.jsonl?type=channel_msg&days=30&limit=500", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Has-More"); got != "false" {
		t.Errorf("X-Has-More = %q, want false", got)
	}
	if got := rec.Header().Get("X-Returned-Events"); got != "3" {
		t.Errorf("X-Returned-Events = %q, want 3", got)
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 channel_msg lines, got %d:\n%s", len(lines), rec.Body.String())
	}
	if !strings.Contains(lines[0], "msg-old") || !strings.Contains(lines[1], "msg-mid") || !strings.Contains(lines[2], "msg-new") {
		t.Fatalf("unexpected chronological order:\n%s", rec.Body.String())
	}
}

func TestHandleRecentEvents_LimitAndHasMoreAndEmptyAndAuth(t *testing.T) {
	ts, provider := newTestServer(t, "secret")

	// Auth gate: 401 without bearer token.
	respUnauth, err := http.Get(ts.URL + "/api/events/recent.jsonl?type=channel_msg")
	if err != nil {
		t.Fatal(err)
	}
	respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", respUnauth.StatusCode)
	}

	// Empty events dir -> 200 empty body.
	reqEmpty, _ := http.NewRequest("GET", ts.URL+"/api/events/recent.jsonl?type=channel_msg", nil)
	reqEmpty.Header.Set("Authorization", "Bearer secret")
	respEmpty, err := http.DefaultClient.Do(reqEmpty)
	if err != nil {
		t.Fatal(err)
	}
	respEmpty.Body.Close()
	if respEmpty.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on empty dir, got %d", respEmpty.StatusCode)
	}

	// Write 3 channel messages -> limit=2 returns newest 2 chronologically with X-Has-More: true.
	if err := os.WriteFile(filepath.Join(provider.eventsDir, "2027-01-01.jsonl"), []byte(
		`{"recorded_at":"2027-01-01T01:00:00Z","event":{"type":"channel_msg","text":"m1"}}`+"\n"+
			`{"recorded_at":"2027-01-01T02:00:00Z","event":{"type":"channel_msg","text":"m2"}}`+"\n"+
			`{"recorded_at":"2027-01-01T03:00:00Z","event":{"type":"channel_msg","text":"m3"}}`+"\n",
	), 0644); err != nil {
		t.Fatal(err)
	}

	reqLim, _ := http.NewRequest("GET", ts.URL+"/api/events/recent.jsonl?type=channel_msg&limit=2", nil)
	reqLim.Header.Set("Authorization", "Bearer secret")
	respLim, err := http.DefaultClient.Do(reqLim)
	if err != nil {
		t.Fatal(err)
	}
	defer respLim.Body.Close()
	if respLim.Header.Get("X-Has-More") != "true" || respLim.Header.Get("X-Total-Events") != "3" {
		t.Fatalf("unexpected headers: has_more=%q total=%q", respLim.Header.Get("X-Has-More"), respLim.Header.Get("X-Total-Events"))
	}
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, rErr := respLim.Body.Read(buf)
		if n > 0 {
			sb.Write(buf[:n])
		}
		if rErr != nil {
			break
		}
	}
	gotLines := strings.Split(strings.TrimSpace(sb.String()), "\n")
	if len(gotLines) != 2 || !strings.Contains(gotLines[0], `"m2"`) || !strings.Contains(gotLines[1], `"m3"`) {
		t.Fatalf("expected newest 2 lines [m2, m3], got:\n%s", sb.String())
	}
}
