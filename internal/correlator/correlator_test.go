package correlator

import (
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func TestCorrelate_WrongEventType(t *testing.T) {
	c := NewCorrelator(Config{})
	msg := protocol.InboundEvent{Type: protocol.EventAdvert}
	rxLogs := []protocol.RecordedEvent{}
	result := c.Correlate(msg, rxLogs, time.Now())
	if result != nil {
		t.Errorf("Expected nil for non-channel_msg event type, got %+v", result)
	}
}

func TestCorrelate_EmptyRxLogs(t *testing.T) {
	c := NewCorrelator(Config{})
	msg := protocol.InboundEvent{Type: protocol.EventChannelMsg}
	result := c.Correlate(msg, []protocol.RecordedEvent{}, time.Now())
	if result != nil {
		t.Errorf("Expected nil for empty rxLogs, got %+v", result)
	}

	result = c.Correlate(msg, nil, time.Now())
	if result != nil {
		t.Errorf("Expected nil for nil rxLogs, got %+v", result)
	}
}

func TestCorrelate_NoMatchOutsideWindow(t *testing.T) {
	c := NewCorrelator(Config{Window: 10 * time.Second})
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

	msg := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		PathHashes: []string{"abcd1234"},
		PathLen:    2,
		SNR:        5.0,
		RSSI:       -80,
	}

	rxLogs := []protocol.RecordedEvent{
		{
			RecordedAt: now.Add(-20 * time.Second).Format(time.RFC3339), // Outside window
			Event: protocol.InboundEvent{
				PathHashes: []string{"abcd1234"},
				PathLen:    2,
				SNR:        5.0,
				RSSI:       -80,
			},
			Hops:       2,
			PathHashes: []string{"abcd1234"},
			SNR:        5.0,
			RSSI:       -80,
		},
	}

	result := c.Correlate(msg, rxLogs, now)
	if result != nil {
		t.Errorf("Expected nil for RX log outside time window, got %+v", result)
	}
}

func TestCorrelate_NoMatchPathHashMismatch(t *testing.T) {
	c := NewCorrelator(Config{Window: 30 * time.Second})
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

	msg := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		PathHashes: []string{"abcd1234"},
		PathLen:    2,
		SNR:        5.0,
		RSSI:       -80,
	}

	rxLogs := []protocol.RecordedEvent{
		{
			RecordedAt: now.Add(-5 * time.Second).Format(time.RFC3339),
			Event: protocol.InboundEvent{
				PathHashes: []string{"efgh5678"}, // Different hash
				PathLen:    2,
				SNR:        5.0,
				RSSI:       -80,
			},
			Hops:       2,
			PathHashes: []string{"efgh5678"},
			SNR:        5.0,
			RSSI:       -80,
		},
	}

	result := c.Correlate(msg, rxLogs, now)
	if result != nil {
		t.Errorf("Expected nil for path hash mismatch, got %+v", result)
	}
}

func TestCorrelate_NoMatchHopsMismatch(t *testing.T) {
	c := NewCorrelator(Config{Window: 30 * time.Second})
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

	msg := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		PathHashes: []string{"abcd1234"},
		PathLen:    2,
		SNR:        5.0,
		RSSI:       -80,
	}

	rxLogs := []protocol.RecordedEvent{
		{
			RecordedAt: now.Add(-5 * time.Second).Format(time.RFC3339),
			Event: protocol.InboundEvent{
				PathHashes: []string{"abcd1234"},
				PathLen:    3, // Different hops
				SNR:        5.0,
				RSSI:       -80,
			},
			Hops:       3,
			PathHashes: []string{"abcd1234"},
			SNR:        5.0,
			RSSI:       -80,
		},
	}

	result := c.Correlate(msg, rxLogs, now)
	if result != nil {
		t.Errorf("Expected nil for hops mismatch, got %+v", result)
	}
}

func TestCorrelate_NoMatchSNRMismatch(t *testing.T) {
	c := NewCorrelator(Config{Window: 30 * time.Second, SNRTolerance: 2.0})
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

	msg := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		PathHashes: []string{"abcd1234"},
		PathLen:    2,
		SNR:        5.0,
		RSSI:       -80,
	}

	rxLogs := []protocol.RecordedEvent{
		{
			RecordedAt: now.Add(-5 * time.Second).Format(time.RFC3339),
			Event: protocol.InboundEvent{
				PathHashes: []string{"abcd1234"},
				PathLen:    2,
				SNR:        10.0, // Outside tolerance (diff = 5.0 > 2.0)
				RSSI:       -80,
			},
			Hops:       2,
			PathHashes: []string{"abcd1234"},
			SNR:        10.0,
			RSSI:       -80,
		},
	}

	result := c.Correlate(msg, rxLogs, now)
	if result != nil {
		t.Errorf("Expected nil for SNR mismatch, got %+v", result)
	}
}

func TestCorrelate_NoMatchRSSIMismatch(t *testing.T) {
	c := NewCorrelator(Config{Window: 30 * time.Second, RSSITolerance: 5})
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

	msg := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		PathHashes: []string{"abcd1234"},
		PathLen:    2,
		SNR:        5.0,
		RSSI:       -80,
	}

	rxLogs := []protocol.RecordedEvent{
		{
			RecordedAt: now.Add(-5 * time.Second).Format(time.RFC3339),
			Event: protocol.InboundEvent{
				PathHashes: []string{"abcd1234"},
				PathLen:    2,
				SNR:        5.0,
				RSSI:       -100, // Outside tolerance (diff = 20 > 5)
			},
			Hops:       2,
			PathHashes: []string{"abcd1234"},
			SNR:        5.0,
			RSSI:       -100,
		},
	}

	result := c.Correlate(msg, rxLogs, now)
	if result != nil {
		t.Errorf("Expected nil for RSSI mismatch, got %+v", result)
	}
}

func TestCorrelate_SuccessfulMatch(t *testing.T) {
	c := NewCorrelator(Config{Window: 30 * time.Second})
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

	msg := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		PathHashes: []string{"abcd1234", "efgh5678"},
		PathLen:    2,
		SNR:        5.0,
		RSSI:       -80,
	}

	rxLogs := []protocol.RecordedEvent{
		{
			RecordedAt: now.Add(-10 * time.Second).Format(time.RFC3339),
			Event: protocol.InboundEvent{
				PathHashes: []string{"abcd1234", "efgh5678"},
				PathLen:    2,
				SNR:        5.5, // Within tolerance (diff = 0.5 < 2.0)
				RSSI:       -82, // Within tolerance (diff = 2 < 5)
			},
			Hops:       2,
			PathHashes: []string{"abcd1234", "efgh5678"},
			SNR:        5.5,
			RSSI:       -82,
		},
	}

	result := c.Correlate(msg, rxLogs, now)
	if result == nil {
		t.Fatal("Expected successful match, got nil")
	}
	if !result.Matched {
		t.Error("Expected Matched=true")
	}
	if result.Hops != 2 {
		t.Errorf("Expected Hops=2, got %d", result.Hops)
	}
	if len(result.PathHashes) != 2 || result.PathHashes[0] != "abcd1234" {
		t.Errorf("Unexpected PathHashes: %+v", result.PathHashes)
	}
	if result.SNR != 5.5 {
		t.Errorf("Expected SNR=5.5, got %f", result.SNR)
	}
	if result.RSSI != -82 {
		t.Errorf("Expected RSSI=-82, got %d", result.RSSI)
	}
}

func TestCorrelate_MultipleRxLogs_ReturnsNewest(t *testing.T) {
	c := NewCorrelator(Config{Window: 30 * time.Second})
	now := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)

	msg := protocol.InboundEvent{
		Type:       protocol.EventChannelMsg,
		PathHashes: []string{"abcd1234"},
		PathLen:    2,
		SNR:        5.0,
		RSSI:       -80,
	}

	rxLogs := []protocol.RecordedEvent{
		{
			RecordedAt: now.Add(-20 * time.Second).Format(time.RFC3339),
			Event: protocol.InboundEvent{
				PathHashes: []string{"abcd1234"},
				PathLen:    2,
				SNR:        5.0,
				RSSI:       -80,
			},
			Hops:       2,
			PathHashes: []string{"abcd1234"},
			SNR:        5.0,
			RSSI:       -80,
		},
		{
			RecordedAt: now.Add(-5 * time.Second).Format(time.RFC3339), // Newest
			Event: protocol.InboundEvent{
				PathHashes: []string{"abcd1234"},
				PathLen:    2,
				SNR:        5.0,
				RSSI:       -80,
			},
			Hops:       2,
			PathHashes: []string{"abcd1234"},
			SNR:        6.0, // Different SNR to distinguish
			RSSI:       -80,
		},
	}

	result := c.Correlate(msg, rxLogs, now)
	if result == nil {
		t.Fatal("Expected successful match, got nil")
	}
	if result.SNR != 6.0 {
		t.Errorf("Expected newest match (SNR=6.0), got SNR=%f", result.SNR)
	}
}

func TestPathHashMatch(t *testing.T) {
	tests := []struct {
		name     string
		a, b     []string
		expected bool
	}{
		{"exact match", []string{"abcd1234"}, []string{"abcd1234"}, true},
		{"case insensitive", []string{"ABCD1234"}, []string{"abcd1234"}, true},
		{"different 2-byte prefix", []string{"abcd1234"}, []string{"efgh5678"}, false},
		{"same first 4 chars", []string{"abcd1234"}, []string{"abcd9999"}, true},
		{"length mismatch", []string{"abcd1234"}, []string{"abcd1234", "efgh5678"}, false},
		{"too short", []string{"abc"}, []string{"abcd"}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := pathHashMatch(tt.a, tt.b)
			if result != tt.expected {
				t.Errorf("pathHashMatch(%v, %v) = %v, expected %v", tt.a, tt.b, result, tt.expected)
			}
		})
	}
}

func TestWithinTolerance(t *testing.T) {
	tests := []struct {
		name     string
		val      float64
		ref      float64
		tol      float64
		expected bool
	}{
		{"exact match", 5.0, 5.0, 2.0, true},
		{"within tolerance", 6.0, 5.0, 2.0, true},
		{"outside tolerance", 8.0, 5.0, 2.0, false},
		{"negative diff", 4.0, 5.0, 2.0, true},
		{"boundary", 7.0, 5.0, 2.0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := withinTolerance(tt.val, tt.ref, tt.tol)
			if result != tt.expected {
				t.Errorf("withinTolerance(%f, %f, %f) = %v, expected %v", tt.val, tt.ref, tt.tol, result, tt.expected)
			}
		})
	}
}

func TestWithinIntTolerance(t *testing.T) {
	tests := []struct {
		name     string
		val      int
		ref      int
		tol      int
		expected bool
	}{
		{"exact match", -80, -80, 5, true},
		{"within tolerance", -78, -80, 5, true},
		{"outside tolerance", -90, -80, 5, false},
		{"negative diff", -82, -80, 5, true},
		{"boundary", -75, -80, 5, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := withinIntTolerance(tt.val, tt.ref, tt.tol)
			if result != tt.expected {
				t.Errorf("withinIntTolerance(%d, %d, %d) = %v, expected %v", tt.val, tt.ref, tt.tol, result, tt.expected)
			}
		})
	}
}
