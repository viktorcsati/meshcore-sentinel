package api

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// handleBundle streams a tar.gz archive containing summary JSON files and recent event logs.
// It uses pure streaming via io.Copy without buffering the entire archive in memory.
func (s *Server) handleBundle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="latest.tar.gz"`)

	gzWriter := gzip.NewWriter(w)
	defer gzWriter.Close()

	tarWriter := tar.NewWriter(gzWriter)
	defer tarWriter.Close()

	// Add summary files
	summariesDir := s.provider.SummariesDir()
	if err := addFilesToTar(tarWriter, summariesDir, "*.summary.json", "summaries/"); err != nil {
		return
	}

	// Add event files (.jsonl and .jsonl.gz)
	eventsDir := s.provider.EventsDir()
	if err := addFilesToTar(tarWriter, eventsDir, "*.jsonl", "events/"); err != nil {
		return
	}
	if err := addFilesToTar(tarWriter, eventsDir, "*.jsonl.gz", "events/"); err != nil {
		return
	}

	tarWriter.Close()
	gzWriter.Close()
}

// addFilesToTar adds files matching the pattern from dir to the tar archive.
// Files are stored with relative paths under prefix to prevent path traversal.
func addFilesToTar(tw *tar.Writer, dir string, pattern string, prefix string) error {
	fullPattern := filepath.Join(dir, pattern)
	matches, err := filepath.Glob(fullPattern)
	if err != nil {
		return err
	}

	for _, match := range matches {
		info, err := os.Stat(match)
		if err != nil || info.IsDir() {
			continue
		}

		baseName := filepath.Base(match)
		header := &tar.Header{
			Name:    prefix + baseName,
			Size:    info.Size(),
			Mode:    0644,
			ModTime: info.ModTime(),
		}

		if err := tw.WriteHeader(header); err != nil {
			return err
		}

		file, err := os.Open(match)
		if err != nil {
			return err
		}

		_, err = io.Copy(tw, file)
		file.Close()
		if err != nil {
			return err
		}
	}

	return nil
}
