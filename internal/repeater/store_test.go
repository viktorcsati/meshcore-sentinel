package repeater

import (
	"testing"
	"time"
)

func TestStorePersistenceQueryAndRetention(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)

	now := time.Now().UTC()
	oldTs := now.Add(-40 * 24 * time.Hour).Format(time.RFC3339)
	recent1 := now.Add(-3 * time.Hour).Format(time.RFC3339)
	recent2 := now.Add(-1 * time.Hour).Format(time.RFC3339)

	t1 := 4.5
	t2 := 6.2
	if err := st.Record(Sample{Timestamp: oldTs, RepeaterID: "hu-bu-xiv-furedi", OK: true, BatteryMV: 3700}, 0); err != nil {
		t.Fatal(err)
	}
	if err := st.Record(Sample{Timestamp: recent1, RepeaterID: "hu-bu-xiv-furedi", OK: true, BatteryMV: 3850, TempC: &t1}, 30); err != nil {
		t.Fatal(err)
	}
	if err := st.Record(Sample{Timestamp: recent2, RepeaterID: "hu-bu-xiv-furedi", OK: true, BatteryMV: 3910, TempC: &t2}, 30); err != nil {
		t.Fatal(err)
	}

	// Reload from disk in fresh Store instance; verify old >30d row was pruned.
	reloaded := NewStore(dir)
	if cnt := reloaded.Count("hu-bu-xiv-furedi"); cnt != 2 {
		t.Fatalf("expected 2 retained samples after 30d prune, got %d", cnt)
	}
	latest := reloaded.Latest("hu-bu-xiv-furedi")
	if latest == nil || latest.BatteryMV != 3910 || latest.TempC == nil || *latest.TempC != 6.2 {
		t.Fatalf("unexpected Latest sample: %+v", latest)
	}
	hist := reloaded.Query("hu-bu-xiv-furedi", now.Add(-2*time.Hour), 0)
	if len(hist) != 1 || hist[0].BatteryMV != 3910 {
		t.Fatalf("unexpected windowed query result: %+v", hist)
	}
}
