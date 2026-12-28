package storage

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
)

// RetentionManager handles gzip rotation, age-based pruning, and storage caps.
type RetentionManager struct {
	dataDir              string
	retentionDays        int
	summaryRetentionDays int
	maxStorageMB         int
	clock                func() time.Time
}

// NewRetentionManager creates a new RetentionManager from configuration.
func NewRetentionManager(cfg config.StorageConfig) *RetentionManager {
	return &RetentionManager{
		dataDir:              cfg.DataDir,
		retentionDays:        cfg.RetentionDays,
		summaryRetentionDays: cfg.SummaryRetentionDays,
		maxStorageMB:         cfg.MaxStorageMB,
		clock:                time.Now,
	}
}

// Run executes the full retention pipeline in order.
func (rm *RetentionManager) Run() error {
	if err := rm.rotateOldFiles(); err != nil {
		return fmt.Errorf("rotate old files: %w", err)
	}
	if err := rm.pruneExpiredGZ(); err != nil {
		return fmt.Errorf("prune expired gz: %w", err)
	}
	if err := rm.enforceMaxStorage(); err != nil {
		return fmt.Errorf("enforce max storage: %w", err)
	}
	if err := rm.cleanSummaries(); err != nil {
		return fmt.Errorf("clean summaries: %w", err)
	}
	return nil
}

// rotateOldFiles compresses .jsonl files older than today into .gz and removes originals.
func (rm *RetentionManager) rotateOldFiles() error {
	eventsDir := filepath.Join(rm.dataDir, "events")
	entries, err := os.ReadDir(eventsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	todayStr := rm.clock().UTC().Format("2006-01-02")

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".gz") {
			continue
		}

		datePrefix := name[:len(name)-len(".jsonl")]
		if datePrefix >= todayStr {
			continue
		} // Never rotate current day's file

		srcPath := filepath.Join(eventsDir, name)
		gzPath := srcPath + ".gz"

		if err := gzipFile(srcPath, gzPath); err != nil {
			return fmt.Errorf("gzip %s: %w", name, err)
		}
		if err := os.Remove(srcPath); err != nil {
			return fmt.Errorf("remove original %s: %w", name, err)
		}
	}
	return nil
}

// gzipFile compresses src into dst using gzip.
func gzipFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	gzWriter := gzip.NewWriter(out)
	if _, err := io.Copy(gzWriter, in); err != nil {
		return err
	}
	return gzWriter.Close()
}

// pruneExpiredGZ deletes .gz files older than retentionDays based on modification time.
func (rm *RetentionManager) pruneExpiredGZ() error {
	if rm.retentionDays <= 0 {
		return nil // Disabled
	}

	eventsDir := filepath.Join(rm.dataDir, "events")
	entries, err := os.ReadDir(eventsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	cutoff := rm.clock().AddDate(0, 0, -rm.retentionDays)

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".jsonl.gz") {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		if info.ModTime().Before(cutoff) {
			path := filepath.Join(eventsDir, name)
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("remove expired %s: %w", name, err)
			}
		}
	}
	return nil
}

// enforceMaxStorage deletes oldest .gz files until total size is under maxStorageMB.
func (rm *RetentionManager) enforceMaxStorage() error {
	if rm.maxStorageMB <= 0 {
		return nil // No cap enforcement
	}

	eventsDir := filepath.Join(rm.dataDir, "events")
	entries, err := os.ReadDir(eventsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	type gzFile struct {
		path string
		size int64
		mod  time.Time
	}

	var gzFiles []gzFile
	var totalSize int64

	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".jsonl.gz") {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		gzFiles = append(gzFiles, gzFile{
			path: filepath.Join(eventsDir, name),
			size: info.Size(),
			mod:  info.ModTime(),
		})
		totalSize += info.Size()
	}

	maxBytes := int64(rm.maxStorageMB) * 1024 * 1024
	if totalSize <= maxBytes {
		return nil
	}

	// Sort oldest first to preserve recent data
	sort.Slice(gzFiles, func(i, j int) bool {
		return gzFiles[i].mod.Before(gzFiles[j].mod)
	})

	for _, gf := range gzFiles {
		if totalSize <= maxBytes {
			break
		}
		if err := os.Remove(gf.path); err != nil {
			return fmt.Errorf("remove %s for storage cap: %w", filepath.Base(gf.path), err)
		}
		totalSize -= gf.size
	}

	return nil
}

// cleanSummaries deletes summary*.json files older than summaryRetentionDays.
func (rm *RetentionManager) cleanSummaries() error {
	if rm.summaryRetentionDays <= 0 {
		return nil // Disabled
	}

	summariesDir := filepath.Join(rm.dataDir, "summaries")
	entries, err := os.ReadDir(summariesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	cutoff := rm.clock().AddDate(0, 0, -rm.summaryRetentionDays)

	for _, entry := range entries {
		name := entry.Name()
		isSummary := strings.HasSuffix(name, ".summary.json") ||
			(strings.HasPrefix(name, "summary") && strings.HasSuffix(name, ".json"))
		if !isSummary {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		if info.ModTime().Before(cutoff) {
			path := filepath.Join(summariesDir, name)
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("remove old summary %s: %w", name, err)
			}
		}
	}
	return nil
}
