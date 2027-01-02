package repeater

import (
	"math"
	"testing"
	"time"
)

func floatPtr(v float64) *float64 { return &v }

func TestVoltageToSoCCurve(t *testing.T) {
	if got := VoltageToSoC(3200, 3300, 4190); got != 0 {
		t.Fatalf("below empty expected 0, got %.1f", got)
	}
	if got := VoltageToSoC(4200, 3300, 4190); got != 100 {
		t.Fatalf("above full expected 100, got %.1f", got)
	}
	mid := VoltageToSoC(3800, 3300, 4190)
	if math.Abs(mid-56.0) > 1.0 {
		t.Fatalf("expected ~56%% at 3800mV, got %.1f%%", mid)
	}
	if !(VoltageToSoC(3650, 3300, 4190) < VoltageToSoC(3900, 3300, 4190)) {
		t.Fatal("SoC curve must increase monotonically with voltage")
	}
}

func TestComputeForecast_SurplusSolarCycle(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var samples []Sample
	// 5 days of diurnal solar cycling: drains overnight (~3.90V) and recharges midday (~4.16V), slight upward trend.
	for h := 0; h < 120; h++ {
		ts := start.Add(time.Duration(h) * time.Hour)
		hourOfDay := h % 24
		var mv int
		var temp float64
		if hourOfDay >= 8 && hourOfDay <= 16 {
			// Charging phase toward 4160 mV.
			progress := float64(hourOfDay-8) / 8.0
			mv = 3900 + int(progress*260)
			temp = 8.0 + progress*7.0
		} else {
			// Discharging phase overnight (~16h losing ~260mV total -> ~16mV/hr).
			nightH := hourOfDay - 16
			if nightH < 0 {
				nightH += 24
			}
			mv = 4160 - nightH*16
			temp = 4.0 - float64(nightH)*0.15
		}
		samples = append(samples, Sample{
			Timestamp:  ts.Format(time.RFC3339),
			RepeaterID: "furedi",
			OK:         true,
			BatteryMV:  mv,
			TempC:      floatPtr(temp),
		})
	}

	fc := ComputeForecast(samples, 3300, 4190, 3200, start.Add(120*time.Hour))
	if fc.Status != "surplus" {
		t.Fatalf("expected surplus status on repeating solar recharge cycle, got %+v", fc)
	}
	if !fc.HasDelta24h {
		t.Fatalf("expected HasDelta24h=true on 120h dataset, got %+v", fc)
	}
	if fc.EstimatedEmptyHours != nil {
		t.Fatalf("expected nil EstimatedEmptyHours on surplus cycle, got %v", *fc.EstimatedEmptyHours)
	}
	if fc.NightDrainSoCPerHr <= 0 || fc.EstLoadMA <= 0 || fc.EstLoadMW <= 0 {
		t.Fatalf("expected positive night drain and 3200mAh load estimates, got %+v", fc)
	}
	if fc.ZeroSunAutonomyHours == nil || *fc.ZeroSunAutonomyHours < 20 {
		t.Fatalf("expected reasonable ZeroSunAutonomyHours, got %+v", fc.ZeroSunAutonomyHours)
	}
	if fc.FreezingChargeRisk {
		t.Fatal("did not expect freezing_charge_risk when latest temp > 0")
	}
}

func TestComputeForecast_CloudyDeficitETAAndFreezingAlert(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	var samples []Sample
	// 4 days losing ~7.5% SoC per day steadily (~40mV/day from 3950mV down to ~3770mV).
	for h := 0; h < 96; h++ {
		ts := start.Add(time.Duration(h) * time.Hour)
		mv := 3950 - h*2 // 2 mV/h net loss -> ~48 mV/day -> ~6%/day SoC loss
		samples = append(samples, Sample{
			Timestamp:  ts.Format(time.RFC3339),
			RepeaterID: "furedi",
			OK:         true,
			BatteryMV:  mv,
			TempC:      floatPtr(-3.2),
		})
	}

	fc := ComputeForecast(samples, 3300, 4190, 3200, start.Add(96*time.Hour))
	if fc.Status != "deficit" {
		t.Fatalf("expected deficit status, got %+v", fc)
	}
	if fc.EstimatedEmptyHours == nil || *fc.EstimatedEmptyHours <= 0 || fc.PredictedEmptyAt == "" {
		t.Fatalf("expected positive depletion ETA and PredictedEmptyAt, got %+v", fc)
	}
	if !fc.FreezingChargeRisk {
		t.Fatal("expected freezing_charge_risk=true at -3.2C")
	}
	if fc.TempCurrentC == nil || *fc.TempCurrentC != -3.2 {
		t.Fatalf("expected TempCurrentC=-3.2, got %+v", fc.TempCurrentC)
	}
}

func TestComputeForecast_CollectingSparseBaseline(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	samples := []Sample{
		{Timestamp: start.Format(time.RFC3339), RepeaterID: "r1", OK: true, BatteryMV: 3864, TempC: floatPtr(12.4)},
		{Timestamp: start.Add(1 * time.Hour).Format(time.RFC3339), RepeaterID: "r1", OK: true, BatteryMV: 3856, TempC: floatPtr(11.9)},
		{Timestamp: start.Add(2 * time.Hour).Format(time.RFC3339), RepeaterID: "r1", OK: true, BatteryMV: 3848, TempC: floatPtr(11.4)},
	}
	fc := ComputeForecast(samples, 3300, 4190, 3200, start.Add(2*time.Hour))
	if fc.Status != "collecting" {
		t.Fatalf("expected collecting status for 2h span, got %+v", fc)
	}
	if fc.CurrentMV != 3848 || fc.ZeroSunAutonomyHours == nil {
		t.Fatalf("expected interim current mV and zero-sun autonomy, got %+v", fc)
	}
	if fc.HasDelta24h || !fc.HasDeltaSpan || fc.DeltaSpanMV != -16 {
		t.Fatalf("expected HasDelta24h=false, HasDeltaSpan=true, DeltaSpanMV=-16, got %+v", fc)
	}
}
