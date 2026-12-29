package app

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/transport"
)

// AutoReconnectEnabled reports whether background radio reconnection is active.
func (r *Runner) AutoReconnectEnabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.autoReconnect
}

// SetAutoReconnect toggles automatic radio reconnection and wakes standby if enabled.
func (r *Runner) SetAutoReconnect(enabled bool) {
	r.mu.Lock()
	r.autoReconnect = enabled
	ch := r.reconnectNotify
	r.mu.Unlock()
	if enabled && ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// TriggerReconnect wakes the reconnect supervisor immediately for an immediate retry.
func (r *Runner) TriggerReconnect() {
	r.mu.RLock()
	ch := r.reconnectNotify
	r.mu.RUnlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
func (r *Runner) currentTransport() transport.Transport { r.mu.RLock(); defer r.mu.RUnlock(); return r.transport }
func (r *Runner) setActiveTransport(tr transport.Transport) { r.mu.Lock(); r.transport = tr; r.mu.Unlock() }
func (r *Runner) clearConnectionState() bool {
	r.mu.Lock()
	was := r.selfInfoReceived
	r.selfInfoReceived = false
	r.transport = nil
	r.mu.Unlock()
	return was
}

func (r *Runner) recordStatusEvent(ev protocol.InboundEvent) {
	r.mu.Lock()
	if ev.Status == "disconnected" && r.lastStatus == "disconnected" {
		r.mu.Unlock()
		return
	}
	r.lastStatus = ev.Status
	r.mu.Unlock()
	r.recordEvent(r.makeRecordedEvent(ev, nil, "", ""))
}

func (r *Runner) recordStatus(status string) {
	r.recordStatusEvent(protocol.InboundEvent{
		Type:      protocol.EventStatus,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Status:    status,
	})
}

func (r *Runner) reconnectBounds() (time.Duration, time.Duration) {
	minSec := r.cfg.Bridge.ReconnectMinSec
	if minSec <= 0 {
		minSec = 5
	}
	maxSec := r.cfg.Bridge.ReconnectMaxSec
	if maxSec < minSec {
		maxSec = 60
	}
	if maxSec < minSec {
		maxSec = minSec
	}
	return time.Duration(minSec) * time.Second, time.Duration(maxSec) * time.Second
}

func (r *Runner) waitBackoff(ctx context.Context, delay time.Duration) bool {
	if r.backoffWait != nil {
		return r.backoffWait(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-r.reconnectNotify:
		return true
	case <-timer.C:
		return true
	}
}

// runSupervised keeps the daemon alive across radio disconnects/BLE handovers
// and reconnects with bounded exponential backoff while AutoReconnect is on.
func (r *Runner) runSupervised(ctx context.Context) error {
	minDelay, maxDelay := r.reconnectBounds()
	delay := minDelay

	for {
		if ctx.Err() != nil {
			r.shutdown(context.Background())
			return nil
		}
		if !r.AutoReconnectEnabled() {
			select {
			case <-ctx.Done():
				r.shutdown(context.Background())
				return nil
			case <-r.reconnectNotify:
				delay = minDelay
				continue
			}
		}

		tr, err := r.transportFactory()
		if err != nil {
			fmt.Fprintf(os.Stderr, "[reconnect] bridge start failed: %v\n", err)
		} else {
			r.setActiveTransport(tr)
			events := tr.Events()
			running := true
			for running {
				select {
				case <-ctx.Done():
					r.shutdown(context.Background())
					return nil
				case ev, ok := <-events:
					if !ok {
						running = false
						break
					}
					r.handleEvent(ev)
				}
			}
			_ = tr.Close()
		}

		wasConnected := r.clearConnectionState()
		r.recordStatus("disconnected")
		if wasConnected {
			delay = minDelay
			r.mu.Lock()
			r.reconnectAttempts = 0
			r.mu.Unlock()
		} else {
			r.mu.Lock()
			r.reconnectAttempts++
			r.mu.Unlock()
		}

		if !r.AutoReconnectEnabled() {
			continue
		}
		if !r.waitBackoff(ctx, delay) {
			r.shutdown(context.Background())
			return nil
		}
		delay *= 2
		if delay > maxDelay {
			delay = maxDelay
		}
	}
}
