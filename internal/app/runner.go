package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/correlator"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/responder"
)

// NewRunner creates a Runner wired via buildRunner helper.
func NewRunner(cfg config.Config) (*Runner, error) {
	return buildRunner(cfg)
}

// startPeriodicFlush flushes buffered events at the configured interval until stopped.
func (r *Runner) startPeriodicFlush(ctx context.Context) func() {
	sec := r.cfg.Storage.FlushIntervalSec
	if sec <= 0 || r.collector == nil {
		return func() {}
	}
	ticker := time.NewTicker(time.Duration(sec) * time.Second)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-done:
				ticker.Stop()
				return
			case <-ticker.C:
				_ = r.collector.Flush()
			}
		}
	}()
	return func() { close(done) }
}

// Run blocks until ctx is cancelled, processing events from transport.Events().
// When a transportFactory is configured, Run supervises reconnects automatically.
func (r *Runner) Run(ctx context.Context) error {
	stopFlush := r.startPeriodicFlush(ctx)
	defer stopFlush()
	stopRepeaters := r.startRepeaterPoller(ctx)
	defer stopRepeaters()
	if r.transportFactory != nil {
		return r.runSupervised(ctx)
	}
	events := r.transport.Events()
	for {
		select {
		case <-ctx.Done():
			r.shutdown(context.Background())
			return nil
		case ev, ok := <-events:
			if !ok {
				r.shutdown(context.Background())
				return nil
			}
			r.handleEvent(ev)
		}
	}
}

// handleEvent dispatches based on event type.
func (r *Runner) handleEvent(ev protocol.InboundEvent) {
	switch ev.Type {
	case protocol.EventSelfInfo:
		r.handleSelfInfo(ev)
	case protocol.EventNodesSync:
		if r.atlas != nil {
			for _, n := range ev.Nodes {
				r.atlas.UpsertNode(n)
			}
		}
	case protocol.EventAdvert:
		if r.atlas != nil && ev.BotPubKey != "" {
			r.atlas.UpsertNode(protocol.NodeInfo{
				PublicKey: ev.BotPubKey,
				Name:      ev.BotName,
				Lat:       ev.Lat,
				Lon:       ev.Lon,
				NodeType:  ev.NodeType,
			})
		}
		rec := r.makeRecordedEvent(ev, nil, "", "")
		r.recordEvent(rec)
	case protocol.EventRXLogData:
		r.correlator.AddRXLog(ev)
		if r.atlas != nil {
			r.atlas.IngestRXLogHex(ev.PacketHex)
		}
		r.recordRXLog(ev)
	case protocol.EventChannelMsg:
		r.handleChannelMsg(ev)
	case protocol.EventRepeaterTelemetry:
		r.handleRepeaterTelemetry(ev)
	case protocol.EventStatus:
		r.recordStatusEvent(ev)
	default:
		rec := r.makeRecordedEvent(ev, nil, "", "")
		r.recordEvent(rec)
	}
}

// handleSelfInfo updates gate bot identity and records the event.
func (r *Runner) handleSelfInfo(ev protocol.InboundEvent) {
	r.gate.SetBotIdentity(ev.BotName, ev.BotPubKey)
	r.mu.Lock()
	r.selfInfoReceived = true
	r.lastStatus = "connected"
	r.lastConnectAt = r.now()
	if ev.BotName != "" {
		r.liveBotName = ev.BotName
	}
	if len(ev.Channels) > 0 {
		chs := append([]protocol.ChannelInfo(nil), ev.Channels...)
		sort.Slice(chs, func(i, j int) bool { return chs[i].Idx < chs[j].Idx })
		r.channels = chs
	}
	r.mu.Unlock()
	rec := r.makeRecordedEvent(ev, nil, "", "")
	r.recordEvent(rec)
}

// handleChannelMsg dispatches through registry, evaluates safety gate, records decision, and sends TX reply if appropriate.
func (r *Runner) handleChannelMsg(ev protocol.InboundEvent) {
	match := r.correlator.Match(ev)

	r.mu.RLock()
	observeOnly := r.cfg.ObserveOnly
	lastConn := r.lastConnectAt
	botName := r.liveBotName
	if botName == "" {
		botName = r.cfg.BotName
	}
	botPubKey := r.cfg.BotPubKey
	r.mu.RUnlock()

	now := r.now()
	withinSync := !lastConn.IsZero() && now.Sub(lastConn) <= 15*time.Second
	if r.deduper != nil && r.deduper.SeenOrMark(ev, withinSync) {
		return
	}
	if ev.SenderTimestamp > 0 && now.Unix()-ev.SenderTimestamp > 120 {
		decision := ""
		reason := ""
		if r.gate.IsChannelAllowed(ev.ChannelName) {
			decision = "ignored_stale"
			reason = "stale_backlog"
		}
		rec := r.makeRecordedEvent(ev, match, decision, "")
		rec.SuppressReason = reason
		if r.atlas != nil {
			pathHashes := ev.PathHashes
			if match != nil && match.Matched && len(match.PathHashes) > 0 {
				pathHashes = match.PathHashes
			}
			originLoc, pathLocs := r.atlas.ResolvePath(ev.Sender, ev.SenderPubKey, pathHashes)
			rec.OriginLocation = originLoc
			rec.PathLocations = pathLocs
		}
		r.recordEvent(rec)
		return
	}

	ctx := responder.Context{
		Event:      ev,
		PathHashes: nil,
		Hops:       0,
		SNR:        0,
		RSSI:       0,
		BotName:    botName,
		BotPubKey:  botPubKey,
	}
	pathHashes := ev.PathHashes
	hops := ev.PathLen
	if match != nil && match.Matched {
		ctx.PathHashes = match.PathHashes
		ctx.Hops = match.Hops
		ctx.SNR = match.SNR
		ctx.RSSI = match.RSSI
		if len(match.PathHashes) > 0 {
			pathHashes = match.PathHashes
		}
		if match.Hops > 0 {
			hops = match.Hops
		}
	}

	var originLoc *protocol.HopLocation
	var pathLocs []protocol.HopLocation
	if r.atlas != nil {
		originLoc, pathLocs = r.atlas.ResolvePath(ev.Sender, ev.SenderPubKey, pathHashes)
		ctx.Origin = formatOriginSummary(originLoc, hops)
	}

	reply, matched := r.registry.Dispatch(ctx)
	decision, reason := r.gate.EvaluateWithReason(ev)
	recordedDecision := decision
	recordedReason := reason
	if reason == "monitor_only" {
		recordedDecision = ""
		recordedReason = ""
	}

	rec := r.makeRecordedEvent(ev, match, recordedDecision, "")
	rec.SuppressReason = recordedReason
	rec.OriginLocation = originLoc
	rec.PathLocations = pathLocs
	if matched && (decision == protocol.DecisionReplied || decision == protocol.DecisionDryRun) {
		rec.ReplyText = reply.Text
	}
	r.recordEvent(rec)

	if decision == protocol.DecisionReplied && !observeOnly && matched {
		r.sendTX(reply)
	}
}

// sendTX applies jitter and sends the reply via transport.
func (r *Runner) sendTX(reply responder.Reply) {
	jitter := r.jitter()
	if jitter > 0 {
		r.sleepFunc(jitter)
	}
	cmd := protocol.OutboundCommand{
		Cmd:        protocol.CmdSendChannelMsg,
		ChannelIdx: reply.ChannelIdx,
		Text:       reply.Text,
	}
	tr := r.currentTransport()
	if tr == nil {
		return
	}
	err := tr.Send(context.Background(), cmd)
	if err != nil {
		fmt.Printf("TX send error: %v\n", err)
	}
}

// recordRXLog records an RX log event to collector.
func (r *Runner) recordRXLog(ev protocol.InboundEvent) {
	rec := r.makeRecordedEvent(ev, nil, "", "")
	r.recordEvent(rec)
}

// makeRecordedEvent builds a RecordedEvent from inbound event and optional correlation/decision/reply.
func (r *Runner) makeRecordedEvent(ev protocol.InboundEvent, match *correlator.CorrelationResult, decision, replyText string) protocol.RecordedEvent {
	rec := protocol.RecordedEvent{
		SchemaVersion: protocol.SchemaVersion,
		RecordedAt:    time.Now().UTC().Format(time.RFC3339),
		Event:         ev,
		Hops:          0,
		PathHashes:    nil,
		SNR:           0,
		RSSI:          0,
		Decision:      decision,
		ReplyText:     replyText,
	}
	if match != nil && match.Matched {
		rec.Hops = match.Hops
		rec.PathHashes = match.PathHashes
		rec.SNR = match.SNR
		rec.RSSI = match.RSSI
	} else if ev.Type == protocol.EventChannelMsg || ev.Type == protocol.EventRXLogData {
		rec.Hops = ev.PathLen
		rec.PathHashes = ev.PathHashes
		rec.SNR = ev.SNR
		rec.RSSI = ev.RSSI
	}
	return rec
}

func formatOriginSummary(loc *protocol.HopLocation, hops int) string {
	if loc == nil {
		if hops == 0 {
			return "direct"
		}
		return ""
	}
	var parts []string
	if loc.Town != "" {
		parts = append(parts, loc.Town)
	}
	if loc.CountryCode != "" {
		parts = append(parts, loc.CountryCode)
	} else if loc.Country != "" {
		parts = append(parts, loc.Country)
	}
	return strings.Join(parts, ", ")
}
