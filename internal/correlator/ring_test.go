package correlator

import (
	"testing"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

func fixedCorrelator(now *time.Time) *Correlator {
	c := NewCorrelator(Config{Window: 30 * time.Second, RingSize: 3})
	c.now = func() time.Time { return *now }
	return c
}

func TestCorrelate_RawChannelMsgIsEnrichedFromRXLog(t *testing.T) {
	now := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	c := fixedCorrelator(&now)
	// Real MeshCore channel_msg: no path hashes, no RSSI, no SNR.
	msg := protocol.InboundEvent{Type: protocol.EventChannelMsg, Sender: "Alice", Text: "ping"}
	rx := []protocol.RecordedEvent{{
		RecordedAt: now.Add(-3 * time.Second).Format(time.RFC3339),
		Event:      protocol.InboundEvent{Type: protocol.EventRXLogData},
		Hops:       2, PathHashes: []string{"aabb", "ccdd"}, SNR: 6.5, RSSI: -91,
	}}
	res := c.Correlate(msg, rx, now)
	if res == nil || !res.Matched || res.Hops != 2 || res.SNR != 6.5 || res.RSSI != -91 || len(res.PathHashes) != 2 {
		t.Fatalf("expected enrichment from rx log, got %+v", res)
	}
}

func TestCorrelate_PacketHashMustAgreeWhenBothPresent(t *testing.T) {
	now := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	c := fixedCorrelator(&now)
	msg := protocol.InboundEvent{Type: protocol.EventChannelMsg, PacketHash: "ABC123"}
	mk := func(hash string) []protocol.RecordedEvent {
		return []protocol.RecordedEvent{{
			RecordedAt: now.Add(-time.Second).Format(time.RFC3339),
			Event:      protocol.InboundEvent{PacketHash: hash},
			Hops:       1, SNR: 4, RSSI: -80,
		}}
	}
	if res := c.Correlate(msg, mk("abc123"), now); res == nil {
		t.Fatal("expected case-insensitive packet hash match")
	}
	if res := c.Correlate(msg, mk("zzz999"), now); res != nil {
		t.Fatalf("expected packet hash mismatch to reject, got %+v", res)
	}
}

func TestCorrelator_AddRXLogAndMatchRingBuffer(t *testing.T) {
	now := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	c := fixedCorrelator(&now)
	c.AddRXLog(protocol.InboundEvent{Type: protocol.EventRXLogData, PacketHash: "p1", PathLen: 1, PathHashes: []string{"aaaa"}, SNR: 3, RSSI: -70})
	c.AddRXLog(protocol.InboundEvent{Type: protocol.EventAdvert}) // ignored: not an rx log
	now = now.Add(5 * time.Second)
	res := c.Match(protocol.InboundEvent{Type: protocol.EventChannelMsg, PacketHash: "p1"})
	if res == nil || res.Hops != 1 || res.RSSI != -70 {
		t.Fatalf("expected ring match, got %+v", res)
	}
	now = now.Add(time.Minute)
	if res := c.Match(protocol.InboundEvent{Type: protocol.EventChannelMsg, PacketHash: "p1"}); res != nil {
		t.Fatalf("expected expired entry to miss, got %+v", res)
	}
	for i := 0; i < 5; i++ {
		c.AddRXLog(protocol.InboundEvent{Type: protocol.EventRXLogData, PacketHash: "x"})
	}
	if len(c.ring) != 3 {
		t.Fatalf("expected ring capped at 3, got %d", len(c.ring))
	}
}
