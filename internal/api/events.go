package api

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// dateRegexp validates strict YYYY-MM-DD format.
var dateRegexp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// openEventFile attempts to open an NDJSON event file for the given date.
// It first tries the plain .jsonl file, then falls back to .jsonl.gz with gzip decompression.
func openEventFile(eventsDir, date string) (io.ReadCloser, error) {
	plainPath := filepath.Join(eventsDir, date+".jsonl")
	f, err := os.Open(plainPath)
	if err == nil {
		return f, nil
	}

	gzPath := filepath.Join(eventsDir, date+".jsonl.gz")
	gzFile, gzErr := os.Open(gzPath)
	if gzErr != nil {
		return nil, fmt.Errorf("event file not found for %s", date)
	}

	gzReader, err := gzip.NewReader(gzFile)
	if err != nil {
		gzFile.Close()
		return nil, fmt.Errorf("failed to create gzip reader: %w", err)
	}

	return &gzReadCloser{gzReader: gzReader, file: gzFile}, nil
}

// gzReadCloser wraps a gzip.Reader and the underlying os.File to ensure both are closed.
type gzReadCloser struct {
	gzReader *gzip.Reader
	file     *os.File
}

func (g *gzReadCloser) Read(p []byte) (int, error) {
	return g.gzReader.Read(p)
}

func (g *gzReadCloser) Close() error {
	err1 := g.gzReader.Close()
	err2 := g.file.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

// handleEvents serves raw NDJSON event files by date with transparent gzip decompression.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/events/")
	// Strip .jsonl or .jsonl.gz suffix if present
	path = strings.TrimSuffix(path, ".jsonl")
	path = strings.TrimSuffix(path, ".gz")

	if path == "recent" {
		s.handleRecentEvents(w, r)
		return
	}

	if path == "" || !dateRegexp.MatchString(path) {
		writeJSONError(w, http.StatusBadRequest, "invalid date format")
		return
	}

	eventsDir := s.provider.EventsDir()
	rc, err := openEventFile(eventsDir, path)

	var liveLines []string
	if live, ok := s.provider.(LiveEventsProvider); ok {
		liveLines = live.BufferedEventsForDate(path)
	}

	if err != nil && len(liveLines) == 0 {
		writeJSONError(w, http.StatusNotFound, "event file not found")
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	if err == nil {
		defer rc.Close()
		io.Copy(w, rc)
	}
	for _, line := range liveLines {
		io.WriteString(w, line+"\n")
	}
}
