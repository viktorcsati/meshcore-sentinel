package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

const (
	defaultRecentDays  = 30
	maxRecentDays      = 90
	defaultRecentLimit = 500
	maxRecentLimit     = 2000
)

type eventTypeProbe struct {
	Type  string `json:"type"`
	Event struct {
		Type string `json:"type"`
	} `json:"event"`
}

func parseClampedInt(raw string, def, minVal, maxVal int) int {
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func matchesEventType(line, wantType string) bool {
	if wantType == "" {
		return true
	}
	var probe eventTypeProbe
	if err := json.Unmarshal([]byte(line), &probe); err != nil {
		return false
	}
	got := probe.Event.Type
	if got == "" {
		got = probe.Type
	}
	return got == wantType
}

// collectMergedDatesAscending collects disk and in-RAM dates sorted oldest -> newest, limited to maxDays.
func (s *Server) collectMergedDatesAscending(maxDays int) ([]string, error) {
	datesDesc, err := extractDatesFromDir(s.provider.EventsDir())
	if err != nil {
		return nil, err
	}
	dateSet := make(map[string]struct{}, len(datesDesc))
	for _, d := range datesDesc {
		if d != "" {
			dateSet[d] = struct{}{}
		}
	}
	if live, ok := s.provider.(LiveEventsProvider); ok {
		for _, d := range live.BufferedDates() {
			if d != "" {
				dateSet[d] = struct{}{}
			}
		}
	}
	dates := make([]string, 0, len(dateSet))
	for d := range dateSet {
		dates = append(dates, d)
	}
	// Ascending sort (YYYY-MM-DD lexical == chronological).
	for i := 1; i < len(dates); i++ {
		for j := i; j > 0 && dates[j] < dates[j-1]; j-- {
			dates[j], dates[j-1] = dates[j-1], dates[j]
		}
	}
	if len(dates) > maxDays {
		dates = dates[len(dates)-maxDays:]
	}
	return dates, nil
}

// readDateLines loads disk + in-RAM NDJSON lines for a single date, deduplicating exact lines.
func (s *Server) readDateLines(eventsDir, date, wantType string) []string {
	seen := make(map[string]struct{})
	var out []string

	if rc, err := openEventFile(eventsDir, date); err == nil {
		sc := bufio.NewScanner(rc)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			if _, dup := seen[line]; dup {
				continue
			}
			seen[line] = struct{}{}
			if matchesEventType(line, wantType) {
				out = append(out, line)
			}
		}
		rc.Close()
	}

	if live, ok := s.provider.(LiveEventsProvider); ok {
		for _, raw := range live.BufferedEventsForDate(date) {
			line := strings.TrimSpace(raw)
			if line == "" {
				continue
			}
			if _, dup := seen[line]; dup {
				continue
			}
			seen[line] = struct{}{}
			if matchesEventType(line, wantType) {
				out = append(out, line)
			}
		}
	}
	return out
}

// handleRecentEvents serves merged multi-day NDJSON events sorted oldest -> newest.
func (s *Server) handleRecentEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := parseClampedInt(q.Get("days"), defaultRecentDays, 1, maxRecentDays)
	limit := parseClampedInt(q.Get("limit"), defaultRecentLimit, 1, maxRecentLimit)
	wantType := strings.TrimSpace(q.Get("type"))

	dates, err := s.collectMergedDatesAscending(days)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to read events directory")
		return
	}

	eventsDir := s.provider.EventsDir()
	var matched []string
	for _, d := range dates {
		matched = append(matched, s.readDateLines(eventsDir, d, wantType)...)
	}

	total := len(matched)
	hasMore := false
	if len(matched) > limit {
		hasMore = true
		matched = matched[len(matched)-limit:]
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Dates-Included", strings.Join(dates, ","))
	w.Header().Set("X-Total-Events", strconv.Itoa(total))
	w.Header().Set("X-Returned-Events", strconv.Itoa(len(matched)))
	w.Header().Set("X-Has-More", strconv.FormatBool(hasMore))
	w.WriteHeader(http.StatusOK)
	for _, line := range matched {
		_, _ = w.Write([]byte(line + "\n"))
	}
}
