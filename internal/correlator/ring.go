package correlator

import (
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
)

// AddRXLog buffers an rx_log_data event (bounded ring) so later channel_msg events can be enriched.
func (c *Correlator) AddRXLog(ev protocol.InboundEvent) {
	if ev.Type != protocol.EventRXLogData {
		return
	}
	rec := protocol.RecordedEvent{
		SchemaVersion: protocol.SchemaVersion,
		RecordedAt:    c.now().UTC().Format(time.RFC3339),
		Event:         ev,
		Hops:          ev.PathLen,
		PathHashes:    ev.PathHashes,
		SNR:           ev.SNR,
		RSSI:          ev.RSSI,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ring = append(c.ring, rec)
	if over := len(c.ring) - c.cfg.RingSize; over > 0 {
		c.ring = append([]protocol.RecordedEvent(nil), c.ring[over:]...)
	}
}

// Match correlates msg against the buffered RX logs using the correlator clock.
func (c *Correlator) Match(msg protocol.InboundEvent) *CorrelationResult {
	c.mu.Lock()
	snapshot := append([]protocol.RecordedEvent(nil), c.ring...)
	c.mu.Unlock()
	return c.Correlate(msg, snapshot, c.now())
}
