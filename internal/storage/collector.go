package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// Collector buffers protocol.RecordedEvent entries in memory and flushes them to date-partitioned NDJSON files.
type Collector struct {
	cfg           config.StorageConfig
	captureMode   string
	logRXRaw      bool
	logAdverts    bool
	logOtherChans bool
	allowedChans  []string
	mu            sync.Mutex
	buffer        []string
	bufferDates   []string
	bufferedBytes int64
	lastFlushAt   time.Time
	diskBytes     int64
	clock         func() time.Time
}

// NewCollector creates a new Collector with the given configuration and filter flags.
func NewCollector(cfg config.StorageConfig, captureMode string, logRXRaw, logAdverts, logOtherChannels bool) *Collector {
	return &Collector{
		cfg:           cfg,
		captureMode:   captureMode,
		logRXRaw:      logRXRaw,
		logAdverts:    logAdverts,
		logOtherChans: logOtherChannels,
		allowedChans:  append([]string(nil), DefaultAllowedChannels...),
		buffer:        make([]string, 0),
		bufferDates:   make([]string, 0),
		diskBytes:     0,
		clock:         time.Now,
	}
}

// SetAllowedChannels overrides the channel allowlist whose messages are always captured.
func (c *Collector) SetAllowedChannels(channels []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.allowedChans = append([]string(nil), channels...)
}

// UpdateCaptureSettings updates capture filters and allowed channels safely at runtime.
func (c *Collector) UpdateCaptureSettings(captureMode string, logRXRaw, logAdverts, logOtherChannels bool, allowedChannels []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.captureMode = captureMode
	c.logRXRaw = logRXRaw
	c.logAdverts = logAdverts
	c.logOtherChans = logOtherChannels
	if len(allowedChannels) > 0 {
		c.allowedChans = append([]string(nil), allowedChannels...)
	}
}

// AddEvent marshals the event to JSON and buffers it if it passes capture filters.
func (c *Collector) AddEvent(ev protocol.RecordedEvent) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.shouldCapture(ev) {
		return nil
	}

	line, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}

	c.buffer = append(c.buffer, string(line))
	c.bufferDates = append(c.bufferDates, eventDateKey(ev, c.clock()))
	c.bufferedBytes += int64(len(line))

	if c.cfg.FlushMaxBytes > 0 && c.bufferedBytes >= int64(c.cfg.FlushMaxBytes) {
		return c.flush()
	}

	return nil
}

// shouldCapture checks if the event passes capture mode and channel filters.
func (c *Collector) shouldCapture(ev protocol.RecordedEvent) bool {
	if c.captureMode == "ping_only" {
		isPing := IsPingEvent(ev)
		isReplied := ev.Decision == protocol.DecisionReplied
		if !isPing && !isReplied {
			return false
		}
	}

	return ShouldLogChannelWithAllowed(ev.Event, c.allowedChans, c.logRXRaw, c.logAdverts, c.logOtherChans)
}

// flush writes buffered events to disk and resets counters.
func (c *Collector) flush() error {
	if len(c.buffer) == 0 {
		return nil
	}

	eventsDir := filepath.Join(c.cfg.DataDir, "events")
	if err := os.MkdirAll(eventsDir, 0755); err != nil {
		return fmt.Errorf("create events dir: %w", err)
	}

	now := c.clock()
	filename := now.UTC().Format("2006-01-02") + ".jsonl"
	path := filepath.Join(eventsDir, filename)

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	data := ""
	for i, line := range c.buffer {
		if i > 0 {
			data += "\n"
		}
		data += line
	}
	data += "\n"

	n, err := f.WriteString(data)
	if err != nil {
		return fmt.Errorf("write file: %w", err)
	}

	c.diskBytes += int64(n)
	c.buffer = c.buffer[:0]
	c.bufferDates = c.bufferDates[:0]
	c.bufferedBytes = 0
	c.lastFlushAt = now

	return nil
}

// Flush forces an immediate flush of all buffered events.
func (c *Collector) Flush() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.flush()
}

// Close flushes any remaining buffered events and should be called when done.
func (c *Collector) Close() error {
	return c.Flush()
}

// Stats returns runtime statistics about the collector's state.
func (c *Collector) Stats() map[string]interface{} {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := map[string]interface{}{
		"buffered_count": len(c.buffer),
		"buffered_bytes": c.bufferedBytes,
		"disk_bytes":     c.diskBytes,
	}

	if !c.lastFlushAt.IsZero() {
		stats["last_flush_at"] = c.lastFlushAt.Format(time.RFC3339)
	} else {
		stats["last_flush_at"] = nil
	}

	return stats
}

// eventDateKey returns YYYY-MM-DD from ev.RecordedAt when valid, falling back to now UTC.
func eventDateKey(ev protocol.RecordedEvent, now time.Time) string {
	if len(ev.RecordedAt) >= 10 {
		cand := ev.RecordedAt[:10]
		if _, err := time.Parse("2006-01-02", cand); err == nil {
			return cand
		}
	}
	return now.UTC().Format("2006-01-02")
}

// BufferedDates returns unique YYYY-MM-DD dates currently held in RAM, sorted descending.
func (c *Collector) BufferedDates() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	dateSet := make(map[string]struct{}, len(c.bufferDates))
	for _, d := range c.bufferDates {
		if d != "" {
			dateSet[d] = struct{}{}
		}
	}
	dates := make([]string, 0, len(dateSet))
	for d := range dateSet {
		dates = append(dates, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	return dates
}

// BufferedLinesForDate returns a copy of in-RAM NDJSON lines matching the given YYYY-MM-DD date.
func (c *Collector) BufferedLinesForDate(date string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	var lines []string
	for i, d := range c.bufferDates {
		if d == date {
			lines = append(lines, c.buffer[i])
		}
	}
	return lines
}
