package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/viktorcsati/meshcore-sentinel/internal/api"
	"github.com/viktorcsati/meshcore-sentinel/internal/config"
	"github.com/viktorcsati/meshcore-sentinel/internal/protocol"
	"github.com/viktorcsati/meshcore-sentinel/internal/repeater"
)

const minManualPollGap = 30 * time.Second

// SetDryRun toggles CLI dry-run mode (blocks both channel TX and repeater poll commands).
func (r *Runner) SetDryRun(dry bool) {
	r.mu.Lock()
	r.dryRun = dry
	r.mu.Unlock()
}

func resolveRepeaterPassword(rc config.RepeaterConfig) string {
	if p := strings.TrimSpace(rc.Password); p != "" {
		return rc.Password
	}
	if envName := strings.TrimSpace(rc.PasswordEnv); envName != "" {
		return os.Getenv(envName)
	}
	return ""
}

// startRepeaterPoller ticks every 30s and triggers scheduled polls for due enabled repeaters.
func (r *Runner) startRepeaterPoller(ctx context.Context) func() {
	if r.repeaterStore == nil {
		return func() {}
	}
	ticker := time.NewTicker(30 * time.Second)
	done := make(chan struct{})
	go func() {
		// Short initial delay lets self_info and contact sync settle on startup.
		initTimer := time.NewTimer(15 * time.Second)
		defer initTimer.Stop()
		for {
			select {
			case <-ctx.Done():
				ticker.Stop()
				return
			case <-done:
				ticker.Stop()
				return
			case <-initTimer.C:
				r.pollDueRepeaters(ctx)
			case <-ticker.C:
				r.pollDueRepeaters(ctx)
			}
		}
	}()
	return func() { close(done) }
}

func (r *Runner) pollDueRepeaters(ctx context.Context) {
	r.mu.RLock()
	dryRun := r.dryRun
	selfOK := r.selfInfoReceived
	tr := r.transport
	repeaters := append([]config.RepeaterConfig(nil), r.cfg.Repeaters...)
	lastPollCopy := make(map[string]time.Time, len(r.repeaterLastPoll))
	for k, v := range r.repeaterLastPoll {
		lastPollCopy[k] = v
	}
	r.mu.RUnlock()

	if dryRun || !selfOK || tr == nil || !tr.Connected() || len(repeaters) == 0 {
		return
	}

	now := r.now()
	for _, rc := range repeaters {
		if !rc.Enabled {
			continue
		}
		interval := time.Duration(rc.PollIntervalSec) * time.Second
		if interval <= 0 {
			interval = time.Hour
		}
		lastAt := lastPollCopy[rc.ID]
		if lastAt.IsZero() && r.repeaterStore != nil {
			if latest := r.repeaterStore.Latest(rc.ID); latest != nil {
				if ts, err := time.Parse(time.RFC3339, latest.Timestamp); err == nil {
					lastAt = ts
				}
			}
		}
		if !lastAt.IsZero() && now.Sub(lastAt) < interval {
			continue
		}
		_ = r.dispatchRepeaterPoll(ctx, rc, now)
	}
}

func (r *Runner) dispatchRepeaterPoll(ctx context.Context, rc config.RepeaterConfig, now time.Time) error {
	r.mu.Lock()
	if r.dryRun {
		r.mu.Unlock()
		return errors.New("dry-run active: repeater polling disabled")
	}
	tr := r.transport
	selfOK := r.selfInfoReceived
	if !selfOK || tr == nil || !tr.Connected() {
		r.mu.Unlock()
		return api.ErrRadioDisconnected
	}
	if r.repeaterLastPoll == nil {
		r.repeaterLastPoll = make(map[string]time.Time)
	}
	r.repeaterLastPoll[rc.ID] = now
	r.mu.Unlock()

	pwd := resolveRepeaterPassword(rc)
	if strings.EqualFold(strings.TrimSpace(rc.AuthMode), "acl") {
		pwd = ""
	}
	cmd := protocol.OutboundCommand{
		Cmd:        protocol.CmdPollRepeater,
		RepeaterID: rc.ID,
		PubKey:     rc.PubKey,
		AuthMode:   rc.AuthMode,
		Password:   pwd,
		PathMode:   rc.PathMode,
		Path:       rc.Path,
		RequestID:  fmt.Sprintf("%s-%d", rc.ID, now.UnixNano()),
	}
	if err := tr.Send(ctx, cmd); err != nil {
		return fmt.Errorf("send repeater poll: %w", err)
	}
	return nil
}

// handleRepeaterTelemetry ingests a repeater telemetry response into persistent repeater storage
// and logs a password-free summary entry in the main event collector.
func (r *Runner) handleRepeaterTelemetry(ev protocol.InboundEvent) {
	id := strings.TrimSpace(ev.RepeaterID)
	r.mu.RLock()
	var matchedCfg *config.RepeaterConfig
	for i := range r.cfg.Repeaters {
		rc := r.cfg.Repeaters[i]
		if (id != "" && rc.ID == id) || (ev.PubKey != "" && strings.EqualFold(rc.PubKey, ev.PubKey)) {
			cp := rc
			matchedCfg = &cp
			break
		}
	}
	r.mu.RUnlock()

	if id == "" && matchedCfg != nil {
		id = matchedCfg.ID
	}
	if id == "" {
		id = ev.PubKey
	}

	ok := ev.OK != nil && *ev.OK
	battMV := ev.BatteryMV
	if battMV <= 0 && ev.VoltageV > 0 {
		battMV = int(ev.VoltageV*1000 + 0.5)
	}
	emptyMV, fullMV, retentionDays := 3300, 4190, 365
	if matchedCfg != nil {
		emptyMV = matchedCfg.EmptyMV
		fullMV = matchedCfg.FullMV
		retentionDays = matchedCfg.RetentionDays
	}

	var soc float64
	if ok && battMV > 0 {
		soc = repeater.VoltageToSoC(battMV, emptyMV, fullMV)
	}
	ts := ev.Timestamp
	if strings.TrimSpace(ts) == "" {
		ts = r.now().UTC().Format(time.RFC3339)
	}

	smp := repeater.Sample{
		Timestamp:    ts,
		RepeaterID:   id,
		OK:           ok,
		Error:        ev.Error,
		BatteryMV:    battMV,
		SoCPct:       soc,
		TempC:        ev.TempC,
		HumidityPct:  ev.HumidityPct,
		PressureHPa:  ev.PressureHPa,
		UptimeSec:    ev.UptimeSec,
		NoiseFloor:   ev.NoiseFloor,
		LastRSSI:     ev.LastRSSI,
		LastSNR:      ev.LastSNR,
		TxQueueLen:   ev.TxQueueLen,
		NbRecv:       ev.NbRecv,
		NbSent:       ev.NbSent,
		AirtimeSec:   ev.AirtimeSec,
		RxAirtimeSec: ev.RxAirtimeSec,
		RouteMode:    ev.RouteMode,
		RoutePath:    ev.RoutePath,
	}
	if r.repeaterStore != nil {
		_ = r.repeaterStore.Record(smp, retentionDays)
	}
	rec := r.makeRecordedEvent(ev, nil, "", "")
	r.recordEvent(rec)
}

// RepeatersOverview returns masked configs, latest samples, and computed solar forecasts for all configured repeaters.
func (r *Runner) RepeatersOverview() []repeater.Overview {
	r.mu.RLock()
	repeaters := append([]config.RepeaterConfig(nil), r.cfg.Repeaters...)
	lastPollCopy := make(map[string]time.Time, len(r.repeaterLastPoll))
	for k, v := range r.repeaterLastPoll {
		lastPollCopy[k] = v
	}
	r.mu.RUnlock()

	now := r.now().UTC()
	out := make([]repeater.Overview, 0, len(repeaters))
	for _, rc := range repeaters {
		var samples []repeater.Sample
		var latest *repeater.Sample
		if r.repeaterStore != nil {
			samples = r.repeaterStore.Query(rc.ID, now.Add(-14*24*time.Hour), 0)
			latest = r.repeaterStore.Latest(rc.ID)
		}
		fc := repeater.ComputeForecast(samples, rc.EmptyMV, rc.FullMV, rc.CapacityMAh, now)
		ov := repeater.Overview{
			ID:              rc.ID,
			Name:            rc.Name,
			PubKey:          rc.PubKey,
			AuthMode:        rc.AuthMode,
			HasPassword:     strings.TrimSpace(rc.Password) != "" || strings.TrimSpace(rc.PasswordEnv) != "",
			Enabled:         rc.Enabled,
			PollIntervalSec: rc.PollIntervalSec,
			PathMode:        rc.PathMode,
			Path:            rc.Path,
			CapacityMAh:     rc.CapacityMAh,
			EmptyMV:         rc.EmptyMV,
			FullMV:          rc.FullMV,
			RetentionDays:   rc.RetentionDays,
			Latest:          latest,
			Forecast:        fc,
		}
		if lp := lastPollCopy[rc.ID]; !lp.IsZero() {
			ov.LastPollAt = lp.UTC().Format(time.RFC3339)
		} else if latest != nil {
			ov.LastPollAt = latest.Timestamp
		}
		if latest != nil && !latest.OK && latest.Error != "" {
			ov.LastError = latest.Error
		}
		out = append(out, ov)
	}
	return out
}

// RepeaterHistory returns time-series samples for the requested window and its forecast.
func (r *Runner) RepeaterHistory(id string, hours int) (repeater.Overview, []repeater.Sample, error) {
	rc, ok := r.findRepeaterConfig(id)
	if !ok {
		return repeater.Overview{}, nil, fmt.Errorf("repeater %q not found", id)
	}
	if hours <= 0 {
		hours = 168
	}
	if hours > 24*365 {
		hours = 24 * 365
	}
	now := r.now().UTC()
	since := now.Add(-time.Duration(hours) * time.Hour)
	var hist, modelSamples []repeater.Sample
	var latest *repeater.Sample
	if r.repeaterStore != nil {
		hist = r.repeaterStore.Query(rc.ID, since, 0)
		modelSamples = r.repeaterStore.Query(rc.ID, now.Add(-14*24*time.Hour), 0)
		latest = r.repeaterStore.Latest(rc.ID)
	}
	if hist == nil {
		hist = []repeater.Sample{}
	}
	fc := repeater.ComputeForecast(modelSamples, rc.EmptyMV, rc.FullMV, rc.CapacityMAh, now)
	ov := repeater.Overview{
		ID:              rc.ID,
		Name:            rc.Name,
		PubKey:          rc.PubKey,
		AuthMode:        rc.AuthMode,
		HasPassword:     strings.TrimSpace(rc.Password) != "" || strings.TrimSpace(rc.PasswordEnv) != "",
		Enabled:         rc.Enabled,
		PollIntervalSec: rc.PollIntervalSec,
		PathMode:        rc.PathMode,
		Path:            rc.Path,
		CapacityMAh:     rc.CapacityMAh,
		EmptyMV:         rc.EmptyMV,
		FullMV:          rc.FullMV,
		RetentionDays:   rc.RetentionDays,
		Latest:          latest,
		Forecast:        fc,
	}
	if latest != nil {
		ov.LastPollAt = latest.Timestamp
		if !latest.OK {
			ov.LastError = latest.Error
		}
	}
	return ov, hist, nil
}

// PollRepeater triggers an immediate poll if not rate-limited (<30s).
func (r *Runner) PollRepeater(id string) error {
	rc, ok := r.findRepeaterConfig(id)
	if !ok {
		return fmt.Errorf("repeater %q not found", id)
	}
	now := r.now()
	r.mu.RLock()
	last := r.repeaterLastPoll[rc.ID]
	r.mu.RUnlock()
	if !last.IsZero() && now.Sub(last) < minManualPollGap {
		return fmt.Errorf("poll rate-limited: wait %ds before polling %s again", int(minManualPollGap.Seconds()-now.Sub(last).Seconds()+1), rc.ID)
	}
	return r.dispatchRepeaterPoll(context.Background(), rc, now)
}

// UpsertRepeater validates and persists a repeater configuration, keeping any stored password if omitted.
func (r *Runner) UpsertRepeater(rc config.RepeaterConfig) (repeater.Overview, error) {
	r.mu.Lock()
	candidate := cloneConfig(r.cfg)
	idx := -1
	rc.ID = strings.TrimSpace(rc.ID)
	rc.AuthMode = strings.ToLower(strings.TrimSpace(rc.AuthMode))
	for i := range candidate.Repeaters {
		if candidate.Repeaters[i].ID == rc.ID {
			idx = i
			if rc.AuthMode == "acl" {
				rc.Password = ""
				rc.PasswordEnv = ""
			} else {
				if strings.TrimSpace(rc.Password) == "" {
					rc.Password = candidate.Repeaters[i].Password
				}
				if strings.TrimSpace(rc.PasswordEnv) == "" {
					rc.PasswordEnv = candidate.Repeaters[i].PasswordEnv
				}
			}
			break
		}
	}
	if idx >= 0 {
		candidate.Repeaters[idx] = rc
	} else {
		candidate.Repeaters = append(candidate.Repeaters, rc)
	}
	candidate.ApplyRepeaterDefaults()
	if err := candidate.Validate(); err != nil {
		r.mu.Unlock()
		return repeater.Overview{}, err
	}
	if r.configPath != "" {
		if err := config.Save(r.configPath, candidate); err != nil {
			r.mu.Unlock()
			return repeater.Overview{}, err
		}
	}
	r.cfg = candidate
	r.mu.Unlock()

	for _, ov := range r.RepeatersOverview() {
		if ov.ID == rc.ID {
			return ov, nil
		}
	}
	return repeater.Overview{}, nil
}

// DeleteRepeater removes a repeater configuration by ID and persists config.json.
func (r *Runner) DeleteRepeater(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return errors.New("repeater id required")
	}
	r.mu.Lock()
	candidate := cloneConfig(r.cfg)
	kept := make([]config.RepeaterConfig, 0, len(candidate.Repeaters))
	found := false
	for _, rc := range candidate.Repeaters {
		if rc.ID == target {
			found = true
			continue
		}
		kept = append(kept, rc)
	}
	if !found {
		r.mu.Unlock()
		return fmt.Errorf("repeater %q not found", target)
	}
	candidate.Repeaters = kept
	if r.configPath != "" {
		if err := config.Save(r.configPath, candidate); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	r.cfg = candidate
	r.mu.Unlock()
	return nil
}

func (r *Runner) findRepeaterConfig(id string) (config.RepeaterConfig, bool) {
	target := strings.TrimSpace(id)
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, rc := range r.cfg.Repeaters {
		if rc.ID == target {
			return rc, true
		}
	}
	return config.RepeaterConfig{}, false
}
