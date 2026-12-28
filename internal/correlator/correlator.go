package correlator

import (
	"math"
	"strings"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// Config holds tunable parameters for the Correlator.
type Config struct {
	Window        time.Duration // Time window to search for matching RX logs (default: 30s).
	SNRTolerance  float64       // Tolerance for SNR comparison (default: 2.0).
	RSSITolerance int           // Tolerance for RSSI comparison (default: 5).
}

// CorrelationResult holds the enriched context from a matched RX log entry.
type CorrelationResult struct {
	Matched    bool     `json:"matched"`
	Hops       int      `json:"hops"`
	PathHashes []string `json:"path_hashes,omitempty"`
	SNR        float64  `json:"snr"`
	RSSI       int      `json:"rssi"`
	RecordedAt string   `json:"recorded_at"`
}

// Correlator pairs live inbound events with previously recorded RX log entries.
type Correlator struct {
	cfg Config
	now func() time.Time // Injectable clock for deterministic testing.
}

// NewCorrelator creates a new Correlator with sensible defaults if not provided.
func NewCorrelator(cfg Config) *Correlator {
	if cfg.Window == 0 {
		cfg.Window = 30 * time.Second
	}
	if cfg.SNRTolerance == 0 {
		cfg.SNRTolerance = 2.0
	}
	if cfg.RSSITolerance == 0 {
		cfg.RSSITolerance = 5
	}
	return &Correlator{
		cfg: cfg,
		now: time.Now, // Default clock; can be overridden in tests.
	}
}

// pathHashMatch compares the first 4 hex characters (2 bytes) of each hash string.
func pathHashMatch(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) < 4 || len(b[i]) < 4 {
			return false // Not enough characters to compare.
		}
		if !strings.EqualFold(a[i][:4], b[i][:4]) {
			return false
		}
	}
	return true
}

// withinTolerance checks if val is within tol of ref.
func withinTolerance(val, ref float64, tol float64) bool {
	return math.Abs(val-ref) <= tol
}

// withinIntTolerance checks if val is within tol of ref for integers.
func withinIntTolerance(val, ref int, tol int) bool {
	diff := val - ref
	if diff < 0 {
		diff = -diff
	}
	return diff <= tol
}

// Correlate attempts to find a matching RX log entry for the given inbound message.
// It returns nil if:
//   - msg.Type is not EventChannelMsg
//   - rxLogs is empty or nil
//   - No match found within the time window and tolerance criteria
//
// On success, it returns a populated CorrelationResult with data from the matched RX log.
func (c *Correlator) Correlate(msg protocol.InboundEvent, rxLogs []protocol.RecordedEvent, now time.Time) *CorrelationResult {
	if msg.Type != protocol.EventChannelMsg {
		return nil
	}

	if len(rxLogs) == 0 {
		return nil
	}

	// Iterate in reverse (newest first).
	for i := len(rxLogs) - 1; i >= 0; i-- {
		rxLog := rxLogs[i]

		// Parse RecordedAt timestamp.
		recordedTime, err := time.Parse(time.RFC3339, rxLog.RecordedAt)
		if err != nil {
			continue // Skip malformed timestamps.
		}

		// Check if within time window.
		if now.Sub(recordedTime) > c.cfg.Window || recordedTime.After(now) {
			continue // Outside window or future timestamp.
		}

		// Match path hashes (2-byte prefix comparison).
		if !pathHashMatch(msg.PathHashes, rxLog.PathHashes) {
			continue
		}

		// Match hops.
		if msg.PathLen != rxLog.Hops {
			continue
		}

		// Match SNR within tolerance.
		if !withinTolerance(msg.SNR, rxLog.SNR, c.cfg.SNRTolerance) {
			continue
		}

		// Match RSSI within tolerance.
		if !withinIntTolerance(msg.RSSI, rxLog.RSSI, c.cfg.RSSITolerance) {
			continue
		}

		// Found a match!
		return &CorrelationResult{
			Matched:    true,
			Hops:       rxLog.Hops,
			PathHashes: rxLog.PathHashes,
			SNR:        rxLog.SNR,
			RSSI:       rxLog.RSSI,
			RecordedAt: rxLog.RecordedAt,
		}
	}

	return nil // No match found.
}
