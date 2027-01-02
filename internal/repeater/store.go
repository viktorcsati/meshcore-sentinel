package repeater

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var safeIDRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// Store persists per-repeater time-series samples in append-only JSONL under <dataDir>/repeaters/.
type Store struct {
	dir     string
	mu      sync.RWMutex
	samples map[string][]Sample
}

// NewStore opens or initializes a Store at <dataDir>/repeaters and loads existing history.
func NewStore(dataDir string) *Store {
	dir := filepath.Join(dataDir, "repeaters")
	s := &Store{
		dir:     dir,
		samples: make(map[string][]Sample),
	}
	s.loadAll()
	return s
}

func sanitizeRepeaterID(id string) string {
	clean := safeIDRE.ReplaceAllString(strings.TrimSpace(id), "_")
	clean = strings.Trim(clean, "._-")
	if clean == "" {
		return "repeater"
	}
	return clean
}

func (s *Store) filePath(id string) string {
	return filepath.Join(s.dir, sanitizeRepeaterID(id)+".jsonl")
}

func (s *Store) loadAll() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".jsonl") {
			continue
		}
		id := strings.TrimSuffix(ent.Name(), ".jsonl")
		f, err := os.Open(filepath.Join(s.dir, ent.Name()))
		if err != nil {
			continue
		}
		var loaded []Sample
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var smp Sample
			if json.Unmarshal([]byte(line), &smp) == nil {
				if smp.RepeaterID == "" {
					smp.RepeaterID = id
				}
				loaded = append(loaded, smp)
			}
		}
		_ = f.Close()
		sort.Slice(loaded, func(i, j int) bool {
			return parseSampleTime(loaded[i].Timestamp).Before(parseSampleTime(loaded[j].Timestamp))
		})
		s.samples[id] = loaded
	}
}

// Record appends a telemetry sample to memory and disk, pruning samples older than retentionDays when set.
func (s *Store) Record(smp Sample, retentionDays int) error {
	if s == nil {
		return errors.New("repeater store is nil")
	}
	id := sanitizeRepeaterID(smp.RepeaterID)
	if id == "" {
		return errors.New("repeater_id is required")
	}
	smp.RepeaterID = id
	if strings.TrimSpace(smp.Timestamp) == "" {
		smp.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create repeaters dir: %w", err)
	}

	lineBytes, err := json.Marshal(smp)
	if err != nil {
		return fmt.Errorf("marshal repeater sample: %w", err)
	}
	lineBytes = append(lineBytes, '\n')

	path := s.filePath(id)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open repeater file: %w", err)
	}
	_, wErr := f.Write(lineBytes)
	cErr := f.Close()
	if wErr != nil {
		return fmt.Errorf("write repeater sample: %w", wErr)
	}
	if cErr != nil {
		return fmt.Errorf("close repeater file: %w", cErr)
	}

	list := append(s.samples[id], smp)
	if retentionDays > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour)
		pruned := filterSamplesAfter(list, cutoff)
		if len(pruned) < len(list) {
			list = pruned
			_ = rewriteSamplesFile(path, list)
		}
	}
	s.samples[id] = list
	return nil
}

func rewriteSamplesFile(path string, list []Sample) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	for _, smp := range list {
		b, mErr := json.Marshal(smp)
		if mErr != nil {
			continue
		}
		_, _ = f.Write(append(b, '\n'))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func filterSamplesAfter(list []Sample, cutoff time.Time) []Sample {
	if cutoff.IsZero() {
		return list
	}
	out := make([]Sample, 0, len(list))
	for _, smp := range list {
		ts := parseSampleTime(smp.Timestamp)
		if ts.IsZero() || !ts.Before(cutoff) {
			out = append(out, smp)
		}
	}
	return out
}

// Query returns samples for repeater id on or after since (ascending by timestamp), capped to limit if > 0.
func (s *Store) Query(id string, since time.Time, limit int) []Sample {
	if s == nil {
		return nil
	}
	key := sanitizeRepeaterID(id)
	s.mu.RLock()
	list := s.samples[key]
	out := make([]Sample, 0, len(list))
	for _, smp := range list {
		ts := parseSampleTime(smp.Timestamp)
		if !since.IsZero() && !ts.IsZero() && ts.Before(since) {
			continue
		}
		out = append(out, smp)
	}
	s.mu.RUnlock()

	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// Latest returns the most recent sample recorded for repeater id (successful or failed).
func (s *Store) Latest(id string) *Sample {
	if s == nil {
		return nil
	}
	key := sanitizeRepeaterID(id)
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.samples[key]
	if len(list) == 0 {
		return nil
	}
	cp := list[len(list)-1]
	return &cp
}

// LatestSuccess returns the most recent successful sample with valid battery_mv.
func (s *Store) LatestSuccess(id string) *Sample {
	if s == nil {
		return nil
	}
	key := sanitizeRepeaterID(id)
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := s.samples[key]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].OK && list[i].BatteryMV > 0 {
			cp := list[i]
			return &cp
		}
	}
	return nil
}

// Count returns total stored samples for repeater id.
func (s *Store) Count(id string) int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.samples[sanitizeRepeaterID(id)])
}
