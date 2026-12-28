package storage

import (
	"encoding/json"
	"fmt"
	"os"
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
