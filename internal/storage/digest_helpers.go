package storage

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// writeSummary marshals and writes the summary to disk.
func (g *DigestGenerator) writeSummary(summary DigestOutput, path string) error {
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal summary: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write summary file: %w", err)
	}

	return nil
}

// topNFromMap returns the top N keys sorted by count descending.
func topNFromMap(m map[string]int, n int) []string {
	type kv struct {
		Key   string
		Value int
	}
	var ss []kv
	for k, v := range m {
		ss = append(ss, kv{k, v})
	}
	sort.Slice(ss, func(i, j int) bool {
		if ss[i].Value != ss[j].Value {
			return ss[i].Value > ss[j].Value // Descending by count
		}
		return strings.ToLower(ss[i].Key) < strings.ToLower(ss[j].Key) // Tie-break alphabetically
	})

	result := make([]string, 0, n)
	for i, kv := range ss {
		if i >= n {
			break
		}
		result = append(result, kv.Key)
	}
	return result
}

// openDayEvents opens the day's events: active <dataDir>/events/<date>.jsonl, rotated
// <dataDir>/events/<date>.jsonl.gz, then the legacy <dataDir>/<date>.jsonl. Returns (nil, nil) when none exist.
func (g *DigestGenerator) openDayEvents(date string) (io.ReadCloser, error) {
	candidates := []string{
		filepath.Join(g.dataDir, "events", date+".jsonl"),
		filepath.Join(g.dataDir, "events", date+".jsonl.gz"),
		filepath.Join(g.dataDir, date+".jsonl"),
	}
	for _, p := range candidates {
		f, err := os.Open(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("open input file: %w", err)
		}
		if !strings.HasSuffix(p, ".gz") {
			return f, nil
		}
		zr, zerr := gzip.NewReader(f)
		if zerr != nil {
			f.Close()
			return nil, fmt.Errorf("open gzip input: %w", zerr)
		}
		return &gzReadCloser{Reader: zr, f: f}, nil
	}
	return nil, nil
}

type gzReadCloser struct {
	*gzip.Reader
	f *os.File
}

func (z *gzReadCloser) Close() error {
	_ = z.Reader.Close()
	return z.f.Close()
}
