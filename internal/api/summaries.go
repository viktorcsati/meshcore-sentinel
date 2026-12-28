package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// extractDate parses YYYY-MM-DD from a filename matching *.summary.json.
// Returns the date string and true if successful, or empty string and false otherwise.
func extractDate(filename string) (string, bool) {
	base := filepath.Base(filename)
	if !strings.HasSuffix(base, ".summary.json") {
		return "", false
	}
	// Expected format: YYYY-MM-DD.summary.json
	// Date is first 10 characters
	if len(base) < 10 {
		return "", false
	}
	date := base[:10]
	// Basic validation: check for YYYY-MM-DD pattern (digits and dashes)
	for i, c := range date {
		if i == 4 || i == 7 {
			if c != '-' {
				return "", false
			}
		} else if c < '0' || c > '9' {
			return "", false
		}
	}
	return date, true
}

// handleSummariesList returns a JSON array of YYYY-MM-DD date strings sorted descending.
func (s *Server) handleSummariesList(w http.ResponseWriter, r *http.Request) {
	dir := s.provider.SummariesDir()

	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to read summaries directory")
		return
	}

	dates := []string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		date, ok := extractDate(entry.Name())
		if !ok {
			continue
		}
		dates = append(dates, date)
	}

	sort.Sort(sort.Reverse(sort.StringSlice(dates)))

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(dates)
}

// handleLatestSummary serves the raw JSON content of the newest summary file.
func (s *Server) handleLatestSummary(w http.ResponseWriter, r *http.Request) {
	dir := s.provider.SummariesDir()

	pattern := filepath.Join(dir, "*.summary.json")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		writeJSONError(w, http.StatusNotFound, "no summary files found")
		return
	}

	// Find lexicographically largest filename (newest date given YYYY-MM-DD format)
	var newest string
	for _, match := range matches {
		if newest == "" || filepath.Base(match) > filepath.Base(newest) {
			newest = match
		}
	}

	content, err := os.ReadFile(newest)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to read summary file")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(content)
}
