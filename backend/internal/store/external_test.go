package store

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"traffic-platform/internal/model"
)

const activeExternalTestSource = "digitraffic-lapinjarvi"

func externalTestLocations() []model.Intersection {
	return []model.Intersection{
		{ID: "digitraffic-lapinjarvi:23014:1", Name: "Road 6 Lapinjärvi, Kimonkylä · Kouvola", Zone: "Lapinjärvi", Direction: "Kouvola", Latitude: 60.699375, Longitude: 26.302983, ExternalID: "digitraffic-tms:23014", Source: activeExternalTestSource},
		{ID: "digitraffic-lapinjarvi:23014:2", Name: "Road 6 Lapinjärvi, Kimonkylä · Porvoo", Zone: "Lapinjärvi", Direction: "Porvoo", Latitude: 60.699375, Longitude: 26.302983, ExternalID: "digitraffic-tms:23014", Source: activeExternalTestSource},
	}
}

func TestActiveSourceRestartRetainsDemoHistoryAndIsolatesMetrics(t *testing.T) {
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", "")
	t.Setenv("DEMO_DATA", "true")
	path := filepath.Join(t.TempDir(), "migration.db")
	before, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	before.GenerateDemoEvents(time.Now().UTC())
	demoCount := 0
	for _, event := range before.events {
		if event.Source == "simulator" {
			demoCount++
		}
	}
	if demoCount == 0 {
		t.Fatal("test requires a persisted legacy simulator history")
	}
	oldAlerts := len(before.alerts)
	beforeTotal := before.DataStatus().TotalEvents

	// Even if the old launch environment still says DEMO_DATA=true, selecting
	// a real metric source must stop demo production after loading persisted state.
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", activeExternalTestSource)
	real, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if real.DataStatus().DemoEnabled || real.GenerateDemoEvents(time.Now().UTC().Add(5*time.Minute)) != 0 {
		t.Fatal("active real source must disable a persisted demo flag and generator")
	}
	if len(real.events) != beforeTotal || len(real.alerts) != oldAlerts {
		t.Fatal("switching active source must preserve saved events and alerts")
	}
	if got := real.Overview(); got.TotalVehicles != 0 || got.AvgSpeed != 0 || got.ActiveAlerts != 0 || got.DataFreshness != "暂无事件数据" {
		t.Fatalf("legacy data leaked into an empty real-source overview: %+v", got)
	}
	if len(real.TopIntersections(10)) != 0 || len(real.ListAlerts("all", "all")) != 0 {
		t.Fatal("legacy ranking or alert leaked into active city")
	}
	locations := externalTestLocations()
	real.RegisterIntersections(locations)
	window := time.Now().UTC().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	events := []model.Event{
		{ID: "fixed-window-1", IntersectionID: locations[0].ID, EventTime: window, VehicleCount: 10, AvgSpeed: 80, Source: activeExternalTestSource},
		{ID: "fixed-window-2", IntersectionID: locations[1].ID, EventTime: window, VehicleCount: 20, AvgSpeed: 50, Source: activeExternalTestSource},
		// Another source can remain in storage even with the real station ID.
		{ID: "foreign-source", IntersectionID: locations[0].ID, EventTime: window, VehicleCount: 9999, AvgSpeed: 1, Source: "imported-other-city"},
	}
	inserted, duplicate, rejected := real.AddEvents(events)
	if inserted != 3 || duplicate != 0 || rejected != 0 {
		t.Fatalf("unexpected batch outcome: %d/%d/%d", inserted, duplicate, rejected)
	}
	got := real.Overview()
	if got.TotalVehicles != 30 || math.Abs(got.AvgSpeed-60) > 0.01 {
		t.Fatalf("source isolation failed: %+v", got)
	}
	if len(real.TopIntersections(10)) != 2 {
		t.Fatal("expected only two real monitored directions")
	}
	for _, summary := range real.DataStatus().DataSources {
		if summary.Name == "simulator" {
			t.Fatalf("legacy simulator history must stay stored but be hidden from active-source status: %+v", summary)
		}
	}
	if real.DataStatus().TotalEvents != 2 {
		t.Fatalf("active-source event total includes archived or other-source data: %+v", real.DataStatus())
	}
	if demoCount == 0 || len(real.events) != beforeTotal+3 {
		t.Fatal("legacy demo history was deleted during source isolation")
	}
	if real.DataStatus().ActiveMetricSource != activeExternalTestSource {
		t.Fatal("active source missing from status")
	}

	restarted, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range locations {
		found := false
		for _, actual := range restarted.intersections {
			if actual.ID == expected.ID {
				found = true
				if actual != expected {
					t.Fatalf("station metadata not retained: got=%+v want=%+v", actual, expected)
				}
			}
		}
		if !found {
			t.Fatalf("missing registered station %s after restart", expected.ID)
		}
	}
	if restarted.Overview().TotalVehicles != 30 || restarted.DataStatus().TotalEvents != 2 || len(restarted.events) != beforeTotal+3 {
		t.Fatalf("real metrics or history changed after restart: %+v", restarted.DataStatus())
	}
}

func TestActiveSourceStatusHidesArchivedDataAndProviders(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", activeExternalTestSource)
	s := New()
	locations := externalTestLocations()
	s.RegisterIntersections(locations)
	s.AddEvent(model.Event{ID: "active", IntersectionID: locations[0].ID, EventTime: time.Now().UTC(), VehicleCount: 5, AvgSpeed: 60, Source: activeExternalTestSource})
	s.AddEvent(model.Event{ID: "archived", IntersectionID: "A-101", EventTime: time.Now().UTC(), VehicleCount: 500, AvgSpeed: 10, Source: "simulator"})
	s.SetExternalSources([]model.ExternalSourceStatus{{Name: "simulator", Kind: "simulated"}, {Name: activeExternalTestSource, Kind: "digitraffic-tms"}, {Name: activeExternalTestSource + "-history", Kind: "digitraffic-history"}, {Name: "hangzhou-city-congestion-index", Kind: "city-congestion-index"}})
	status := s.DataStatus()
	if status.TotalEvents != 1 || len(status.DataSources) != 1 || status.DataSources[0].Name != activeExternalTestSource {
		t.Fatalf("archived sources visible in active status: %+v", status)
	}
	if len(status.ExternalSources) != 2 || status.ExternalSources[0].Name != activeExternalTestSource || status.ExternalSources[1].Name != activeExternalTestSource+"-history" {
		t.Fatalf("unrelated source status visible: %+v", status.ExternalSources)
	}
}

func TestTrendDeltaUsesObservedEndpointsOnly(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", activeExternalTestSource)
	s := New()
	location := externalTestLocations()[0]
	s.RegisterIntersections([]model.Intersection{location})
	start := time.Now().UTC().Truncate(time.Hour).Add(-3 * time.Hour)
	end := start.Add(4 * time.Hour)
	s.AddEvents([]model.Event{{ID: "first", IntersectionID: location.ID, EventTime: start, VehicleCount: 10, AvgSpeed: 50, Source: activeExternalTestSource}, {ID: "last", IntersectionID: location.ID, EventTime: start.Add(2 * time.Hour), VehicleCount: 20, AvgSpeed: 60, Source: activeExternalTestSource}})
	trend := s.TrendFiltered(model.TrendQuery{Metric: "vehicles", StartTime: &start, EndTime: &end, Interval: "1h"})
	if trend.Delta != 100 {
		t.Fatalf("empty edge buckets skewed delta: %+v", trend)
	}
}

func TestExternalBatchDeduplicatesWithinBatchAndAfterRestart(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", activeExternalTestSource)
	path := filepath.Join(t.TempDir(), "batch.db")
	s, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	location := externalTestLocations()[0]
	s.RegisterIntersections([]model.Intersection{location})
	event := model.Event{ID: "same-window", IntersectionID: location.ID, EventTime: time.Now().UTC().Add(-5 * time.Minute), VehicleCount: 12, AvgSpeed: 62, Source: activeExternalTestSource}
	bad := event
	bad.ID = "invalid"
	bad.IntersectionID = "unknown"
	inserted, duplicate, rejected := s.AddEvents([]model.Event{event, event, bad})
	if inserted != 1 || duplicate != 1 || rejected != 1 || s.DataStatus().TotalEvents != 1 {
		t.Fatalf("incorrect batch result: %d/%d/%d status=%+v", inserted, duplicate, rejected, s.DataStatus())
	}
	reopened, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	conflicting := event
	conflicting.VehicleCount = 999
	inserted, duplicate, rejected = reopened.AddEvents([]model.Event{conflicting})
	if inserted != 0 || duplicate != 1 || rejected != 0 || reopened.Overview().TotalVehicles != 12 {
		t.Fatalf("retry changed stored window: %d/%d/%d overview=%+v", inserted, duplicate, rejected, reopened.Overview())
	}
}

func TestTrendHasDataSeparatesMeasuredZeroFromMissingWindow(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", activeExternalTestSource)
	s := New()
	location := externalTestLocations()[0]
	s.RegisterIntersections([]model.Intersection{location})
	start := time.Now().UTC().Truncate(5 * time.Minute).Add(-20 * time.Minute)
	end := start.Add(15 * time.Minute)
	s.AddEvents([]model.Event{
		{ID: "zero-observation", IntersectionID: location.ID, EventTime: start, VehicleCount: 0, AvgSpeed: 0, Source: activeExternalTestSource},
		{ID: "third-window", IntersectionID: location.ID, EventTime: start.Add(10 * time.Minute), VehicleCount: 7, AvgSpeed: 42, Source: activeExternalTestSource},
		{ID: "other-source-middle", IntersectionID: location.ID, EventTime: start.Add(5 * time.Minute), VehicleCount: 77, AvgSpeed: 42, Source: "other-source"},
	})
	trend := s.TrendFiltered(model.TrendQuery{Metric: "vehicles", Interval: "5m", IntersectionID: location.ID, StartTime: &start, EndTime: &end})
	if len(trend.Points) != 3 {
		t.Fatalf("unexpected points: %+v", trend.Points)
	}
	if !trend.Points[0].HasData || trend.Points[0].TotalVehicles != 0 || trend.Points[1].HasData || trend.Points[1].TotalVehicles != 0 || !trend.Points[2].HasData || trend.Points[2].TotalVehicles != 7 {
		t.Fatalf("measured zero/missing/source isolation lost: %+v", trend.Points)
	}
}
