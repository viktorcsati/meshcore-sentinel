package correlator

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

const defaultRingSize = 64

// Config holds tunable parameters for the Correlator.
type Config struct {
	Window        time.Duration // Time window to search for matching RX logs (default: 30s).
	SNRTolerance  float64       // Tolerance for SNR comparison (default: 2.0).
	RSSITolerance int           // Tolerance for RSSI comparison (default: 5).
	RingSize      int           // Max buffered RX logs for AddRXLog/Match (default: 64).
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
	cfg  Config
	now  func() time.Time // Injectable clock for deterministic testing.
	mu   sync.Mutex
	ring []protocol.RecordedEvent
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
	if cfg.RingSize <= 0 {
		cfg.RingSize = defaultRingSize
	}
	return &Correlator{cfg: cfg, now: time.Now}
}

// pathHashMatch compares common byte-aligned prefix length (min 2 hex chars, up to 4) for 1B/2B hashes.
func pathHashMatch(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) < 2 || len(b[i]) < 2 || len(a[i])%2 != 0 || len(b[i])%2 != 0 {
			return false
		}
		n := len(a[i])
		if len(b[i]) < n {
			n = len(b[i])
		}
		if n > 4 {
			n = 4
		}
		if !strings.EqualFold(a[i][:n], b[i][:n]) {
			return false
		}
	}
	return true
}

func withinTolerance(val, ref float64, tol float64) bool { return math.Abs(val-ref) <= tol }

func withinIntTolerance(val, ref int, tol int) bool {
	diff := val - ref
	if diff < 0 {
		diff = -diff
	}
	return diff <= tol
}

// rxView returns an RX log's hop/path/signal values, preferring the recorded top-level fields.
func rxView(rx protocol.RecordedEvent) (hops int, hashes []string, snr float64, rssi int) {
	hops, hashes, snr, rssi = rx.Hops, rx.PathHashes, rx.SNR, rx.RSSI
	if hops == 0 {
		hops = rx.Event.PathLen
	}
	if len(hashes) == 0 {
		hashes = rx.Event.PathHashes
	}
	if snr == 0 {
		snr = rx.Event.SNR
	}
	if rssi == 0 {
		rssi = rx.Event.RSSI
	}
	return
}

// matches applies only the checks both sides can actually answer: a raw channel_msg often has no
// path hashes, SNR or RSSI, and those are exactly the fields the RX log is meant to supply.
func (c *Correlator) matches(msg protocol.InboundEvent, rx protocol.RecordedEvent) bool {
	if msg.PacketHash != "" && rx.Event.PacketHash != "" && !strings.EqualFold(msg.PacketHash, rx.Event.PacketHash) {
		return false
	}
	hops, hashes, snr, rssi := rxView(rx)
	if len(msg.PathHashes) > 0 && len(hashes) > 0 && !pathHashMatch(msg.PathHashes, hashes) {
		return false
	}
	if msg.PathLen > 0 && hops > 0 && msg.PathLen != hops {
		return false
	}
	if msg.SNR != 0 && snr != 0 && !withinTolerance(msg.SNR, snr, c.cfg.SNRTolerance) {
		return false
	}
	if msg.RSSI != 0 && rssi != 0 && !withinIntTolerance(msg.RSSI, rssi, c.cfg.RSSITolerance) {
		return false
	}
	return true
}

// Correlate finds the newest RX log within the window that is compatible with msg, or nil.
func (c *Correlator) Correlate(msg protocol.InboundEvent, rxLogs []protocol.RecordedEvent, now time.Time) *CorrelationResult {
	if msg.Type != protocol.EventChannelMsg || len(rxLogs) == 0 {
		return nil
	}
	for i := len(rxLogs) - 1; i >= 0; i-- {
		rx := rxLogs[i]
		recorded, err := time.Parse(time.RFC3339, rx.RecordedAt)
		if err != nil || recorded.After(now) || now.Sub(recorded) > c.cfg.Window {
			continue
		}
		if !c.matches(msg, rx) {
			continue
		}
		hops, hashes, snr, rssi := rxView(rx)
		return &CorrelationResult{Matched: true, Hops: hops, PathHashes: hashes, SNR: snr, RSSI: rssi, RecordedAt: rx.RecordedAt}
	}
	return nil
}
