package api

import (
	"encoding/json"
	"net/http"
	"os"

	"regexp"
	"sort"
)

// dateFileRegexp extracts YYYY-MM-DD from event filenames (*.jsonl or *.jsonl.gz).
var dateFileRegexp = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\.jsonl(\.gz)?$`)

// extractDatesFromDir scans a directory for event files and returns sorted unique dates.
func extractDatesFromDir(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}

	dateSet := make(map[string]struct{})
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		matches := dateFileRegexp.FindStringSubmatch(name)
		if len(matches) > 1 {
			dateSet[matches[1]] = struct{}{}
		}
	}

	dates := make([]string, 0, len(dateSet))
	for d := range dateSet {
		dates = append(dates, d)
	}

	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	return dates, nil
}

// handleDates returns a JSON array of all available event dates sorted descending.
func (s *Server) handleDates(w http.ResponseWriter, r *http.Request) {
	eventsDir := s.provider.EventsDir()

	dates, err := extractDatesFromDir(eventsDir)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to read events directory")
		return
	}

	if live, ok := s.provider.(LiveEventsProvider); ok {
		dateSet := make(map[string]struct{}, len(dates))
		for _, d := range dates {
			dateSet[d] = struct{}{}
		}
		for _, d := range live.BufferedDates() {
			if d != "" {
				dateSet[d] = struct{}{}
			}
		}
		merged := make([]string, 0, len(dateSet))
		for d := range dateSet {
			merged = append(merged, d)
		}
		sort.Sort(sort.Reverse(sort.StringSlice(merged)))
		dates = merged
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(dates)
}
