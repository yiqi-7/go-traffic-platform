package store

import (
	"path/filepath"
	"testing"
	"time"

	"traffic-platform/internal/model"
)

func nativeWindowStore(t *testing.T, path string) *Store {
	t.Helper()
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", activeExternalTestSource)
	s, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	s.RegisterIntersections([]model.Intersection{
		{ID: "hour", Name: "Hourly road", Zone: "Helsinki", Source: activeExternalTestSource},
		{ID: "fine", Name: "Five-minute road", Zone: "Lapinjärvi", Source: activeExternalTestSource},
	})
	return s
}

func windowEvent(id, intersection string, start time.Time, seconds, count int, speed float64, kind string) model.Event {
	return model.Event{ID: id, IntersectionID: intersection, EventTime: start, VehicleCount: count, AvgSpeed: speed, Source: activeExternalTestSource, WindowSeconds: seconds, MeasurementKind: kind}
}

func TestNativeHourlyMetricsKeepTheirResolutionAndSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "windows.db")
	s := nativeWindowStore(t, path)
	start := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	s.AddEvents([]model.Event{windowEvent("hour-rate", "hour", start, 3600, 120, 42, "rate")})
	if len(s.aggregates["hour"]) != 0 || len(s.aggregates1m["hour"]) != 0 {
		t.Fatal("an hourly count was assigned to a short aggregation bucket")
	}
	trend := s.TrendFiltered(model.TrendQuery{Range: "6h", Metric: "vehicles", Region: "Helsinki"})
	if trend.IntervalSeconds != 3600 || len(trend.Points) != 6 || trend.Unit != "辆 / 小时" {
		t.Fatalf("hourly source must enforce hourly trend: %+v", trend)
	}
	var total int
	for _, point := range trend.Points {
		total += point.TotalVehicles
	}
	if total != 120 {
		t.Fatalf("hourly count changed: %d", total)
	}
	customStart, customEnd := start.Add(-time.Hour), start.Add(2*time.Hour)
	custom := s.TrendFiltered(model.TrendQuery{Metric: "vehicles", Region: "Helsinki", Interval: "5m", StartTime: &customStart, EndTime: &customEnd})
	if custom.IntervalSeconds != 3600 || len(custom.Points) != 3 || custom.Points[1].TotalVehicles != 120 {
		t.Fatalf("custom fine request fabricated sub-hour resolution: %+v", custom)
	}
	partialStart, partialEnd := start.Add(30*time.Minute), start.Add(90*time.Minute)
	partial := s.TrendFiltered(model.TrendQuery{Metric: "vehicles", Region: "Helsinki", Interval: "5m", StartTime: &partialStart, EndTime: &partialEnd})
	if len(partial.Points) != 0 {
		t.Fatalf("partial native hours must not be shifted into requested range: %+v", partial)
	}
	reopened, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.OverviewFiltered("Helsinki"); got.TotalVehicles != 120 || got.WindowSeconds != 3600 || got.AvgSpeed != 42 {
		t.Fatalf("hourly native summary lost after restart: %+v", got)
	}
	if got := reopened.events[0]; got.WindowSeconds != 3600 || got.MeasurementKind != "rate" {
		t.Fatalf("event provenance lost after restart: %+v", got)
	}
}

func TestRawHistorySupersedesOverlappingRatesWithoutDeletingProvenance(t *testing.T) {
	s := nativeWindowStore(t, "")
	start := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	s.AddEvents([]model.Event{
		windowEvent("hour", "hour", start, 3600, 120, 50, "rate"),
		windowEvent("fine-rate", "hour", start.Add(10*time.Minute), 300, 11, 55, "rate"),
	})
	if got := s.ExportEvents("", nil, nil); len(got) != 1 || got[0].ID != "hour" {
		t.Fatalf("coarse and fine rates overlap: %+v", got)
	}
	s.AddEvents([]model.Event{
		windowEvent("raw-a", "hour", start.Add(5*time.Minute), 300, 3, 60, "raw"),
		windowEvent("raw-b", "hour", start.Add(15*time.Minute), 300, 4, 70, "raw"),
	})
	// Once the raw file covers this hour it replaces all rate-derived windows,
	// including rate windows which have no matching occupied raw event.
	selected := s.ExportEvents("", nil, nil)
	if len(selected) != 2 || len(s.events) != 4 {
		t.Fatalf("raw selection or retained provenance wrong: selected=%+v saved=%d", selected, len(s.events))
	}
	end := start.Add(time.Hour)
	trend := s.TrendFiltered(model.TrendQuery{Metric: "vehicles", Interval: "1h", StartTime: &start, EndTime: &end, Region: "Helsinki"})
	if len(trend.Points) != 1 || trend.Points[0].TotalVehicles != 7 {
		t.Fatalf("hourly and raw traffic counted more than once: %+v", trend)
	}
}

func TestMixedNativeOverviewNormalizesCountsAndSpeedWeights(t *testing.T) {
	s := nativeWindowStore(t, "")
	start := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	s.AddEvents([]model.Event{
		windowEvent("hour", "hour", start, 3600, 120, 40, "rate"),
		windowEvent("fine", "fine", start.Add(time.Hour), 300, 10, 80, "rate"),
	})
	got := s.Overview()
	if got.TotalVehicles != 240 || got.AvgSpeed != 60 || got.WindowSeconds != 3600 || !got.CountNormalized {
		t.Fatalf("native durations skewed total or weighted speed: %+v", got)
	}
	regional := s.OverviewFiltered("Lapinjärvi")
	if regional.TotalVehicles != 10 || regional.WindowSeconds != 300 || regional.CountNormalized {
		t.Fatalf("uniform native count must retain its own window: %+v", regional)
	}
	for _, row := range s.TopIntersections(10) {
		if row.IntersectionID == "hour" && (row.TotalVehicles != 120 || row.WindowSeconds != 3600) {
			t.Fatalf("hourly ranking lost native units: %+v", row)
		}
	}
}

func TestRawUpgradeReplacesEstimateExactlyOnceAndSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raw-upgrade.db")
	s := nativeWindowStore(t, path)
	start := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	rate := windowEvent("same-window", "hour", start, 300, 11, 55, "rate")
	raw := windowEvent("same-window", "hour", start, 300, 7, 60, "raw")
	s.AddEvents([]model.Event{rate})
	inserted, duplicate, rejected := s.AddEvents([]model.Event{raw})
	if inserted != 1 || duplicate != 0 || rejected != 0 || len(s.events) != 1 {
		t.Fatalf("raw upgrade was not applied atomically: %d/%d/%d saved=%d", inserted, duplicate, rejected, len(s.events))
	}
	raw.VehicleCount = 999
	inserted, duplicate, rejected = s.AddEvents([]model.Event{raw})
	if inserted != 0 || duplicate != 1 || rejected != 0 {
		t.Fatalf("repeated raw backfill was not idempotent: %d/%d/%d", inserted, duplicate, rejected)
	}
	reopened, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.events[0]; got.MeasurementKind != "raw" || got.VehicleCount != 7 || got.AvgSpeed != 60 {
		t.Fatalf("raw upgrade not retained after restart: %+v", got)
	}
}

func TestRegionFreshnessAndHourlyAlertSuppression(t *testing.T) {
	s := nativeWindowStore(t, "")
	start := time.Now().UTC().Truncate(time.Hour).Add(-3 * time.Hour)
	events := []model.Event{windowEvent("old-hour", "hour", start, 3600, 120, 5, "rate"), windowEvent("fresh-fine", "fine", time.Now().UTC().Add(-5*time.Minute), 300, 10, 80, "rate")}
	for i := 0; i < 3; i++ {
		events = append(events, windowEvent("old-low-"+string(rune('a'+i)), "hour", start.Add(-time.Duration(15-i*5)*time.Minute), 300, 10, 5, "raw"))
	}
	s.AddEvents(events)
	if got := s.OverviewFiltered("Helsinki"); got.DataFreshness != "3 小时前" {
		t.Fatalf("another region falsely refreshed Helsinki: %+v", got)
	}
	s.mu.Lock()
	s.detectAlertsLocked(time.Now().UTC())
	s.mu.Unlock()
	if len(s.ListAlertsFiltered("all", "all", nil, nil, "Helsinki")) != 0 {
		t.Fatal("5-minute low-speed rule fired for an hourly source")
	}
}
