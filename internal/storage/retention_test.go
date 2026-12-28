package storage

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
)

// TestRetentionManager_RotateOldFiles verifies that .jsonl files older than today are compressed.
func TestRetentionManager_RotateOldFiles(t *testing.T) {
	tmpDir := t.TempDir()
	eventsDir := filepath.Join(tmpDir, "events")
	if err := os.MkdirAll(eventsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create a file for yesterday and today
	yesterday := time.Date(2025, 3, 14, 10, 0, 0, 0, time.UTC).Format("2006-01-02") + ".jsonl"
	today := time.Date(2025, 3, 15, 10, 0, 0, 0, time.UTC).Format("2006-01-02") + ".jsonl"

	os.WriteFile(filepath.Join(eventsDir, yesterday), []byte("old data"), 0644)
	os.WriteFile(filepath.Join(eventsDir, today), []byte("new data"), 0644)

	cfg := config.StorageConfig{DataDir: tmpDir}
	rm := NewRetentionManager(cfg)
	// Inject clock set to March 15th
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	// Yesterday should be .gz and original gone
	if _, err := os.Stat(filepath.Join(eventsDir, yesterday+".gz")); os.IsNotExist(err) {
		t.Errorf("expected %s.gz to exist", yesterday)
	}
	if _, err := os.Stat(filepath.Join(eventsDir, yesterday)); !os.IsNotExist(err) {
		t.Errorf("expected original %s to be removed", yesterday)
	}

	// Today should still be .jsonl and NOT gzipped
	if _, err := os.Stat(filepath.Join(eventsDir, today)); os.IsNotExist(err) {
		t.Errorf("expected %s to exist (current day)", today)
	}
	if _, err := os.Stat(filepath.Join(eventsDir, today+".gz")); !os.IsNotExist(err) {
		t.Errorf("expected %s.gz NOT to exist for current day", today)
	}
}

// TestRetentionManager_PruneExpiredGZ verifies age-based deletion of .gz files.
func TestRetentionManager_PruneExpiredGZ(t *testing.T) {
	tmpDir := t.TempDir()
	eventsDir := filepath.Join(tmpDir, "events")
	os.MkdirAll(eventsDir, 0755)

	// Create a .gz file with old modification time
	oldFile := filepath.Join(eventsDir, "2024-01-01.jsonl.gz")
	os.WriteFile(oldFile, []byte("compressed"), 0644)
	os.Chtimes(oldFile, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))

	cfg := config.StorageConfig{DataDir: tmpDir, RetentionDays: 30}
	rm := NewRetentionManager(cfg)
	// Clock is March 15th; cutoff would be Feb 13th. Jan 1st is before that.
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Errorf("expected expired file to be pruned")
	}
}

// TestRetentionManager_EnforceMaxStorage verifies pruning oldest files when over budget.
func TestRetentionManager_EnforceMaxStorage(t *testing.T) {
	tmpDir := t.TempDir()
	eventsDir := filepath.Join(tmpDir, "events")
	os.MkdirAll(eventsDir, 0755)

	// Create two .gz files: one old (1KB), one new (1KB). Total 2KB.
	f1 := filepath.Join(eventsDir, "old.jsonl.gz")
	f2 := filepath.Join(eventsDir, "new.jsonl.gz")
	os.WriteFile(f1, make([]byte, 1024), 0644)
	os.Chtimes(f1, time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))
	os.WriteFile(f2, make([]byte, 1024), 0644)
	os.Chtimes(f2, time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC))

	cfg := config.StorageConfig{DataDir: tmpDir, MaxStorageMB: 0} // 0 means no cap
	// We'll manually set max to something small for test via struct access if needed,
	// but let's use a config that allows us to trigger it.
	// Actually, let's use MaxStorageMB = 1 (1MB). But we need >1MB files or change logic.
	// Let's just create enough data.

	// Re-do with larger files for MB testing
	os.Remove(f1)
	os.Remove(f2)
	bigData := make([]byte, 600*1024) // ~600KB each

	f1 = filepath.Join(eventsDir, "old.jsonl.gz")
	f2 = filepath.Join(eventsDir, "new.jsonl.gz")
	os.WriteFile(f1, bigData, 0644)
	os.Chtimes(f1, time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))
	os.WriteFile(f2, bigData, 0644)
	os.Chtimes(f2, time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC))

	cfg = config.StorageConfig{DataDir: tmpDir, MaxStorageMB: 1} // Cap at 1MB
	rm := NewRetentionManager(cfg)
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	// Oldest (f1) should be gone. Newest (f2) should stay.
	if _, err := os.Stat(f1); !os.IsNotExist(err) {
		t.Errorf("expected oldest file to be pruned by storage cap")
	}
	if _, err := os.Stat(f2); os.IsNotExist(err) {
		t.Errorf("expected newest file to remain under storage cap")
	}
}

// TestRetentionManager_CleanSummaries verifies summary*.json cleanup.
func TestRetentionManager_CleanSummaries(t *testing.T) {
	tmpDir := t.TempDir()
	summariesDir := filepath.Join(tmpDir, "summaries")
	os.MkdirAll(summariesDir, 0755)

	oldSummary := filepath.Join(summariesDir, "summary_old.json")
	newSummary := filepath.Join(summariesDir, "summary_new.json")

	os.WriteFile(oldSummary, []byte("{}"), 0644)
	os.Chtimes(oldSummary, time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC))

	os.WriteFile(newSummary, []byte("{}"), 0644)
	os.Chtimes(newSummary, time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))

	cfg := config.StorageConfig{DataDir: tmpDir, SummaryRetentionDays: 30}
	rm := NewRetentionManager(cfg)
	// Clock is March 15th. Cutoff for summaries is Feb 13th.
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if _, err := os.Stat(oldSummary); !os.IsNotExist(err) {
		t.Errorf("expected old summary to be pruned")
	}
	if _, err := os.Stat(newSummary); os.IsNotExist(err) {
		t.Errorf("expected recent summary to remain")
	}
}

// TestRetentionManager_RotatesOldJSONLToGZ verifies that .jsonl files older than today are compressed.
func TestRetentionManager_RotatesOldJSONLToGZ(t *testing.T) {
	tmpDir := t.TempDir()
	eventsDir := filepath.Join(tmpDir, "events")
	if err := os.MkdirAll(eventsDir, 0755); err != nil {
		t.Fatal(err)
	}

	yesterday := time.Date(2025, 3, 14, 10, 0, 0, 0, time.UTC).Format("2006-01-02") + ".jsonl"
	today := time.Date(2025, 3, 15, 10, 0, 0, 0, time.UTC).Format("2006-01-02") + ".jsonl"

	os.WriteFile(filepath.Join(eventsDir, yesterday), []byte("old data"), 0644)
	os.WriteFile(filepath.Join(eventsDir, today), []byte("new data"), 0644)

	cfg := config.StorageConfig{DataDir: tmpDir}
	rm := NewRetentionManager(cfg)
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	gzPath := filepath.Join(eventsDir, yesterday+".gz")
	if _, err := os.Stat(gzPath); os.IsNotExist(err) {
		t.Errorf("expected %s.gz to exist", yesterday)
	} else {
		f, _ := os.Open(gzPath)
		defer f.Close()
		gzReader, _ := gzip.NewReader(f)
		content, _ := io.ReadAll(gzReader)
		if string(content) != "old data" {
			t.Errorf("expected gz content 'old data', got '%s'", string(content))
		}
	}

	if _, err := os.Stat(filepath.Join(eventsDir, yesterday)); !os.IsNotExist(err) {
		t.Errorf("expected original %s to be removed", yesterday)
	}

	if _, err := os.Stat(filepath.Join(eventsDir, today)); os.IsNotExist(err) {
		t.Errorf("expected %s to exist (current day)", today)
	}
	if _, err := os.Stat(filepath.Join(eventsDir, today+".gz")); !os.IsNotExist(err) {
		t.Errorf("expected %s.gz NOT to exist for current day", today)
	}
}

// TestRetentionManager_DeletesExpiredGZFiles verifies age-based deletion of .gz files.
func TestRetentionManager_DeletesExpiredGZFiles(t *testing.T) {
	tmpDir := t.TempDir()
	eventsDir := filepath.Join(tmpDir, "events")
	os.MkdirAll(eventsDir, 0755)

	oldFile := filepath.Join(eventsDir, "2024-01-01.jsonl.gz")
	recentFile := filepath.Join(eventsDir, "2025-03-10.jsonl.gz")

	os.WriteFile(oldFile, []byte("compressed"), 0644)
	os.Chtimes(oldFile, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))

	os.WriteFile(recentFile, []byte("compressed"), 0644)
	os.Chtimes(recentFile, time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC))

	cfg := config.StorageConfig{DataDir: tmpDir, RetentionDays: 30}
	rm := NewRetentionManager(cfg)
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Errorf("expected expired file to be pruned")
	}
	if _, err := os.Stat(recentFile); os.IsNotExist(err) {
		t.Errorf("expected recent file to remain")
	}
}

// TestRetentionManager_EnforcesMaxStorageMB verifies pruning oldest files when over budget.
func TestRetentionManager_EnforcesMaxStorageMB(t *testing.T) {
	tmpDir := t.TempDir()
	eventsDir := filepath.Join(tmpDir, "events")
	os.MkdirAll(eventsDir, 0755)

	bigData := make([]byte, 600*1024) // ~600KB each

	f1 := filepath.Join(eventsDir, "old.jsonl.gz")
	f2 := filepath.Join(eventsDir, "new.jsonl.gz")

	os.WriteFile(f1, bigData, 0644)
	os.Chtimes(f1, time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))

	os.WriteFile(f2, bigData, 0644)
	os.Chtimes(f2, time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 10, 0, 0, 0, 0, time.UTC))

	cfg := config.StorageConfig{DataDir: tmpDir, MaxStorageMB: 1} // Cap at 1MB
	rm := NewRetentionManager(cfg)
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if _, err := os.Stat(f1); !os.IsNotExist(err) {
		t.Errorf("expected oldest file to be pruned by storage cap")
	}
	if _, err := os.Stat(f2); os.IsNotExist(err) {
		t.Errorf("expected newest file to remain under storage cap")
	}
}

// TestRetentionManager_PreservesRecentSummaries verifies summary*.json cleanup.
func TestRetentionManager_PreservesRecentSummaries(t *testing.T) {
	tmpDir := t.TempDir()
	summariesDir := filepath.Join(tmpDir, "summaries")
	os.MkdirAll(summariesDir, 0755)

	oldSummary := filepath.Join(summariesDir, "summary_old.json")
	newSummary := filepath.Join(summariesDir, "summary_new.json")

	os.WriteFile(oldSummary, []byte("{}"), 0644)
	os.Chtimes(oldSummary, time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC))

	os.WriteFile(newSummary, []byte("{}"), 0644)
	os.Chtimes(newSummary, time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC))

	cfg := config.StorageConfig{DataDir: tmpDir, SummaryRetentionDays: 30}
	rm := NewRetentionManager(cfg)
	rm.clock = func() time.Time { return time.Date(2025, 3, 15, 12, 0, 0, 0, time.UTC) }

	if err := rm.Run(); err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if _, err := os.Stat(oldSummary); !os.IsNotExist(err) {
		t.Errorf("expected old summary to be pruned")
	}
	if _, err := os.Stat(newSummary); os.IsNotExist(err) {
		t.Errorf("expected recent summary to remain")
	}
}
