package repeater

import (
	"fmt"
	"math"
	"sort"
	"time"
)

type ocvPoint struct {
	mv  float64
	soc float64
}

// Standard 1S Li-Ion/LiPo open-circuit voltage curve normalized from [3300, 4190] mV.
var liIonCurve = []ocvPoint{
	{3300, 0},
	{3450, 5},
	{3550, 12},
	{3650, 25},
	{3720, 42},
	{3800, 56},
	{3900, 70},
	{4000, 82},
	{4100, 92},
	{4190, 100},
}

// VoltageToSoC converts battery millivolts into a 0..100 State of Charge percentage
// using a piecewise Li-Ion discharge curve linearly mapped to [emptyMV, fullMV].
func VoltageToSoC(mv, emptyMV, fullMV int) float64 {
	if emptyMV <= 0 {
		emptyMV = 3300
	}
	if fullMV <= emptyMV {
		fullMV = emptyMV + 890
	}
	if mv <= emptyMV {
		return 0
	}
	if mv >= fullMV {
		return 100
	}
	// Map custom [emptyMV, fullMV] into standard [3300, 4190] curve coordinate.
	normMV := 3300.0 + float64(mv-emptyMV)*(4190.0-3300.0)/float64(fullMV-emptyMV)
	for i := 1; i < len(liIonCurve); i++ {
		p0, p1 := liIonCurve[i-1], liIonCurve[i]
		if normMV <= p1.mv {
			frac := (normMV - p0.mv) / (p1.mv - p0.mv)
			return round1(p0.soc + frac*(p1.soc-p0.soc))
		}
	}
	return 100
}

func parseSampleTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

type timedPoint struct {
	t   time.Time
	mv  float64
	soc float64
}

// ComputeForecast evaluates battery SoC, overnight load, daily solar recovery, diurnal-safe
// net multi-day slope, zero-sun autonomy, depletion ETA, and temperature safety.
func ComputeForecast(samples []Sample, emptyMV, fullMV, capacityMAh int, now time.Time) Forecast {
	if emptyMV <= 0 {
		emptyMV = 3300
	}
	if fullMV <= emptyMV {
		fullMV = emptyMV + 890
	}
	if capacityMAh <= 0 {
		capacityMAh = 3200
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	fc := Forecast{
		Status:      "collecting",
		Summary:     "Waiting for first successful telemetry sample",
		EmptyMV:     emptyMV,
		FullMV:      fullMV,
		CapacityMAh: capacityMAh,
	}

	cutoff14d := now.Add(-14 * 24 * time.Hour)
	cutoff24h := now.Add(-24 * time.Hour)

	var valid []timedPoint
	var tempLatest *float64
	var tempMin, tempMax float64
	has24hTemp := false

	for _, smp := range samples {
		if !smp.OK || smp.BatteryMV <= 0 {
			continue
		}
		ts := parseSampleTime(smp.Timestamp)
		if ts.IsZero() || ts.Before(cutoff14d) {
			continue
		}
		soc := VoltageToSoC(smp.BatteryMV, emptyMV, fullMV)
		valid = append(valid, timedPoint{t: ts, mv: float64(smp.BatteryMV), soc: soc})

		if smp.TempC != nil {
			v := *smp.TempC
			tempLatest = &v
			if !ts.Before(cutoff24h) {
				if !has24hTemp {
					tempMin, tempMax = v, v
					has24hTemp = true
				} else {
					if v < tempMin {
						tempMin = v
					}
					if v > tempMax {
						tempMax = v
					}
				}
			}
		}
	}

	sort.Slice(valid, func(i, j int) bool { return valid[i].t.Before(valid[j].t) })
	fc.SampleCount = len(valid)
	if len(valid) == 0 {
		return fc
	}

	latest := valid[len(valid)-1]
	fc.CurrentMV = int(math.Round(latest.mv))
	fc.CurrentSoCPct = round1(latest.soc)
	fc.SpanHours = round1(latest.t.Sub(valid[0].t).Hours())

	if tempLatest != nil {
		tv := round1(*tempLatest)
		fc.TempCurrentC = &tv
		if tv <= 0.0 {
			fc.FreezingChargeRisk = true
		}
	}
	if has24hTemp {
		tMin, tMax := round1(tempMin), round1(tempMax)
		fc.TempMin24hC = &tMin
		fc.TempMax24hC = &tMax
	}

	// 24h delta against sample closest to 24h ago.
	if baseline, ok := findBaseline24h(valid, latest.t); ok {
		fc.HasDelta24h = true
		fc.Delta24hMV = int(math.Round(latest.mv - baseline.mv))
		fc.Delta24hSoC = round1(latest.soc - baseline.soc)
	}
	if len(valid) >= 2 {
		fc.HasDeltaSpan = true
		fc.DeltaSpanMV = int(math.Round(latest.mv - valid[0].mv))
		fc.DeltaSpanSoC = round1(latest.soc - valid[0].soc)
	}

	// Estimate discharging slopes across consecutive 20m..4h intervals.
	var drainSoCSlopes, drainMVSlopes []float64
	for i := 1; i < len(valid); i++ {
		dtH := valid[i].t.Sub(valid[i-1].t).Hours()
		if dtH < 0.3 || dtH > 4.0 {
			continue
		}
		dSoC := valid[i].soc - valid[i-1].soc
		dMV := valid[i].mv - valid[i-1].mv
		if dSoC < -0.05 && dMV < 0 {
			drainSoCSlopes = append(drainSoCSlopes, -dSoC/dtH)
			drainMVSlopes = append(drainMVSlopes, -dMV/dtH)
		}
	}
	if len(drainSoCSlopes) > 0 {
		medSoCHr := median(drainSoCSlopes)
		medMVHr := median(drainMVSlopes)
		fc.NightDrainSoCPerHr = round2(medSoCHr)
		fc.NightDrainMVPerHr = round1(medMVHr)
		if medSoCHr > 0.02 {
			autonomy := round1(fc.CurrentSoCPct / medSoCHr)
			fc.ZeroSunAutonomyHours = &autonomy
			loadMA := round1((medSoCHr / 100.0) * float64(capacityMAh))
			fc.EstLoadMA = loadMA
			fc.EstLoadMW = round1(loadMA * (float64(fc.CurrentMV) / 1000.0))
		}
	}

	// Average daily solar recovery across calendar days having multiple readings.
	dayGain := computeAvgDayGain(valid)
	if dayGain > 0 {
		fc.DayGainSoCPerDay = round1(dayGain)
		fc.DayGainMAhPerDay = round1((dayGain / 100.0) * float64(capacityMAh))
	}

	// Need >=24h span and >=6 samples before making multi-day solar sufficiency claims.
	if fc.SpanHours < 24.0 || len(valid) < 6 {
		fc.Summary = fmt.Sprintf("Collecting baseline (%.0fh / 24h min, %d samples)", fc.SpanHours, len(valid))
		return fc
	}

	netSoCDay, netMVDay, okTrend := computeRolling24hTrend(valid)
	if !okTrend {
		// Fallback to full-span endpoint difference if buckets were sparse.
		days := fc.SpanHours / 24.0
		netSoCDay = (latest.soc - valid[0].soc) / days
		netMVDay = (latest.mv - valid[0].mv) / days
	}
	fc.NetSoCPerDay = round2(netSoCDay)
	fc.NetMVPerDay = round1(netMVDay)

	peakSoC := latest.soc
	for _, p := range valid {
		if p.soc > peakSoC {
			peakSoC = p.soc
		}
	}

	switch {
	case fc.NetSoCPerDay >= -0.5 && (fc.NetSoCPerDay >= 0 || peakSoC >= 85):
		fc.Status = "surplus"
		fc.Summary = fmt.Sprintf("Solar sufficient (%+.1f%%/day net)", fc.NetSoCPerDay)
	case fc.NetSoCPerDay >= -3.0 && !(fc.CurrentMV < emptyMV+250 && fc.NetSoCPerDay < 0):
		fc.Status = "marginal"
		fillEmptyETA(&fc, latest.t)
		fc.Summary = fmt.Sprintf("Marginal solar (%+.1f%%/day net)", fc.NetSoCPerDay)
	default:
		fc.Status = "deficit"
		fillEmptyETA(&fc, latest.t)
		fc.Summary = fmt.Sprintf("Solar insufficient (%.1f%%/day net drain)", fc.NetSoCPerDay)
	}
	return fc
}

func fillEmptyETA(fc *Forecast, latestT time.Time) {
	if fc.NetSoCPerDay >= 0 {
		return
	}
	drainPerHr := -fc.NetSoCPerDay / 24.0
	if drainPerHr <= 0.001 {
		return
	}
	hrs := round1(fc.CurrentSoCPct / drainPerHr)
	fc.EstimatedEmptyHours = &hrs
	fc.PredictedEmptyAt = latestT.Add(time.Duration(hrs * float64(time.Hour))).UTC().Format(time.RFC3339)
}

func findBaseline24h(pts []timedPoint, latestT time.Time) (timedPoint, bool) {
	target := latestT.Add(-24 * time.Hour)
	var best timedPoint
	bestDiff := 6 * time.Hour
	found := false
	for _, p := range pts {
		diff := p.t.Sub(target)
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			bestDiff = diff
			best = p
			found = true
		}
	}
	return best, found
}

func computeAvgDayGain(pts []timedPoint) float64 {
	type bounds struct{ min, max float64 }
	byDay := make(map[string]*bounds)
	for _, p := range pts {
		k := p.t.UTC().Format("2006-01-02")
		b, ok := byDay[k]
		if !ok {
			byDay[k] = &bounds{min: p.soc, max: p.soc}
		} else {
			if p.soc < b.min {
				b.min = p.soc
			}
			if p.soc > b.max {
				b.max = p.soc
			}
		}
	}
	var sum float64
	var cnt int
	for _, b := range byDay {
		swing := b.max - b.min
		if swing > 0.5 {
			sum += swing
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return sum / float64(cnt)
}

func computeRolling24hTrend(pts []timedPoint) (netSoCDay, netMVDay float64, ok bool) {
	startT := pts[0].t.Add(24 * time.Hour)
	endT := pts[len(pts)-1].t
	if endT.Before(startT.Add(12 * time.Hour)) {
		return 0, 0, false
	}

	type bucket struct {
		xDays float64
		mv    float64
		soc   float64
	}
	var buckets []bucket
	for t := startT; !t.After(endT); t = t.Add(6 * time.Hour) {
		winStart := t.Add(-24 * time.Hour)
		var sumMV, sumSoC float64
		var cnt int
		for _, p := range pts {
			if !p.t.Before(winStart) && !p.t.After(t) {
				sumMV += p.mv
				sumSoC += p.soc
				cnt++
			}
		}
		if cnt > 0 {
			buckets = append(buckets, bucket{
				xDays: t.Sub(startT).Hours() / 24.0,
				mv:    sumMV / float64(cnt),
				soc:   sumSoC / float64(cnt),
			})
		}
	}
	if len(buckets) < 3 {
		return 0, 0, false
	}

	var sx, sySoC, syMV, sxx, sxySoC, sxyMV float64
	n := float64(len(buckets))
	for _, b := range buckets {
		sx += b.xDays
		sySoC += b.soc
		syMV += b.mv
		sxx += b.xDays * b.xDays
		sxySoC += b.xDays * b.soc
		sxyMV += b.xDays * b.mv
	}
	denom := n*sxx - sx*sx
	if math.Abs(denom) < 1e-9 {
		return 0, 0, false
	}
	return (n*sxySoC - sx*sySoC) / denom, (n*sxyMV - sx*syMV) / denom, true
}

func median(vals []float64) float64 {
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
