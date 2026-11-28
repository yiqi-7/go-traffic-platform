package store

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"traffic-platform/internal/model"
)

func TestStateSurvivesRestart(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	path := t.TempDir() + "/platform.db"
	first := New(path)
	first.seedAlerts(time.Now().UTC())
	first.AddEvent(model.Event{ID: "external-1", IntersectionID: "A-101", EventTime: time.Now().UTC(), VehicleCount: 12, AvgSpeed: 25, Source: "sensor"})
	first.UpdateAlert(1, "acknowledged")
	first.seedRuns(time.Now().UTC())
	job := first.StartImport("sample.csv")
	first.RunAggregation()

	second := New(path)
	status := second.DataStatus()
	if !status.Persistent || status.PersistenceError != "" {
		t.Fatalf("expected persistent store without errors, got %+v", status)
	}
	foundSensorEvent := false
	for _, source := range status.DataSources {
		if source.Name == "sensor" && source.EventCount == 1 {
			foundSensorEvent = true
		}
	}
	if !foundSensorEvent {
		t.Fatalf("sensor event was not restored: %+v", status.DataSources)
	}
	alerts := second.ListAlerts("all", "all")
	if len(alerts) == 0 || alerts[0].Status == "" {
		t.Fatalf("alert state was not restored: %+v", alerts)
	}
	if restored, ok := second.ImportJob(job.ID); !ok || restored.Status != "failed" {
		t.Fatalf("in-flight import should be marked failed on restart, got %+v", restored)
	}
	if len(second.Runs()) <= 6 {
		t.Fatalf("aggregation runs were not restored: %d", len(second.Runs()))
	}
}

func TestAddEventIsIdempotentBySourceAndID(t *testing.T) {
	s := New()
	event := model.Event{ID: "same-id", IntersectionID: "A-101", EventTime: time.Now().UTC(), VehicleCount: 20, AvgSpeed: 30, Source: "sensor"}
	_, inserted := s.AddEvent(event)
	if !inserted {
		t.Fatal("first event should be inserted")
	}
	duplicate, inserted := s.AddEvent(event)
	if inserted || duplicate.VehicleCount != 20 {
		t.Fatalf("duplicate should return original event: inserted=%v event=%+v", inserted, duplicate)
	}
	event.Source = "other-sensor"
	if _, inserted = s.AddEvent(event); !inserted {
		t.Fatal("same event ID from another source should be accepted")
	}
}

func TestImportCSVValidatesRowsAndTracksErrors(t *testing.T) {
	s := New()
	job := s.StartImport("sample.csv")
	data := "intersection_id,event_time,vehicle_count,avg_speed,source\n" +
		"A-101,2026-11-24T08:30:00+08:00,10,30,sensor\n" +
		"UNKNOWN,2026-11-24T08:31:00+08:00,4,20,sensor\n" +
		"A-101,invalid,4,20,sensor\n"
	result := s.ImportCSV(job.ID, strings.NewReader(data))
	if result.Status != "partially_failed" || result.TotalRows != 3 || result.SuccessRows != 1 || result.FailedRows != 2 || result.Progress != 100 {
		t.Fatalf("unexpected import result: %+v", result)
	}
	errors, ok := s.ImportErrors(job.ID)
	if !ok || len(errors) != 2 || errors[0].RawContent == "" {
		t.Fatalf("row errors should include raw input: %+v", errors)
	}
}

func TestImportCSVStreamsLargeFileAndReportsExactRows(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	s := New()
	job := s.StartImport("large.csv")
	var input strings.Builder
	input.WriteString("intersection_id,event_time,vehicle_count,avg_speed,source\n")
	base := time.Now().UTC().Add(-4 * 24 * time.Hour).Truncate(time.Minute)
	for index := 1; index <= 2500; index++ {
		vehicles := "10"
		if index == 1200 {
			vehicles = "bad-value"
		}
		eventTime := base.Add(time.Duration(index) * time.Minute).Format(time.RFC3339)
		if index == 2001 {
			eventTime = "invalid-time"
		}
		fmt.Fprintf(&input, "A-101,%s,%s,25.5,csv\n", eventTime, vehicles)
	}

	result := s.ImportCSV(job.ID, strings.NewReader(input.String()))
	if result.Status != "partially_failed" || result.TotalRows != 2500 || result.SuccessRows != 2498 || result.FailedRows != 2 || result.Progress != 100 {
		t.Fatalf("unexpected large import result: %+v", result)
	}
	errors, ok := s.ImportErrors(job.ID)
	if !ok || len(errors) != 2 {
		t.Fatalf("expected two row errors, got %+v", errors)
	}
	if errors[0].RowNumber != 1201 || errors[1].RowNumber != 2002 {
		t.Fatalf("error rows must retain physical CSV line numbers, got %+v", errors)
	}
	if errors[0].RawContent == "" || errors[1].RawContent == "" {
		t.Fatalf("error rows should preserve the original row content: %+v", errors)
	}

	status := s.DataStatus()
	if status.TotalEvents != 2498 {
		t.Fatalf("successful rows were not written in batches: %+v", status)
	}
}

func TestDemoModeCanBeDisabledForRealData(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	path := t.TempDir() + "/platform.db"
	first := New(path)
	if first.DataStatus().DemoEnabled {
		t.Fatal("demo mode should be disabled by DEMO_DATA=false")
	}
	if first.GenerateDemoEvents(time.Now().UTC()) != 0 {
		t.Fatal("no demo events should be generated when demo mode is disabled")
	}
	second := New(path)
	if second.DataStatus().DemoEnabled {
		t.Fatal("disabled demo mode should survive restart")
	}
}

func TestFilteredQueriesReturnOnlyRequestedWindowsAndStatuses(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	s := New()
	now := time.Now().UTC().Truncate(time.Minute)
	for index, event := range []model.Event{
		{ID: "filter-a-old", IntersectionID: "A-101", EventTime: now.Add(-90 * time.Minute), VehicleCount: 10, AvgSpeed: 30, Source: "sensor"},
		{ID: "filter-a-new", IntersectionID: "A-101", EventTime: now.Add(-20 * time.Minute), VehicleCount: 30, AvgSpeed: 20, Source: "sensor"},
		{ID: "filter-b-new", IntersectionID: "B-118", EventTime: now.Add(-10 * time.Minute), VehicleCount: 50, AvgSpeed: 18, Source: "sensor"},
	} {
		if _, inserted := s.AddEvent(event); !inserted {
			t.Fatalf("event %d was not inserted", index)
		}
	}
	start := now.Add(-30 * time.Minute)
	end := now.Add(-5 * time.Minute)
	trend := s.TrendFiltered(model.TrendQuery{Metric: "vehicles", Interval: "5m", IntersectionID: "A-101", StartTime: &start, EndTime: &end})
	if trend.Range != "custom" || len(trend.Points) == 0 {
		t.Fatalf("unexpected custom trend response: %+v", trend)
	}
	var vehicles int
	for _, point := range trend.Points {
		vehicles += point.TotalVehicles
	}
	if vehicles != 30 {
		t.Fatalf("intersection filter should include only the new A-101 event, got %d vehicles in %+v", vehicles, trend.Points)
	}
	top := s.TopIntersectionsFiltered(10, &start, &end)
	if len(top) != 2 || top[0].IntersectionID != "B-118" {
		t.Fatalf("range ranking should use only events in the requested window, got %+v", top)
	}

	s.alerts = []model.Alert{
		{ID: 1, IntersectionID: "A-101", IntersectionName: "A", Level: "warning", RuleCode: "R1", Status: "new", TriggeredAt: now.Add(-10 * time.Minute)},
		{ID: 2, IntersectionID: "B-118", IntersectionName: "B", Level: "critical", RuleCode: "R2", Status: "resolved", TriggeredAt: now.Add(-2 * time.Hour)},
	}
	if alerts := s.ListAlertsFiltered("all", "all", &start, &end); len(alerts) != 1 || alerts[0].ID != 1 {
		t.Fatalf("alert time filter was ignored: %+v", alerts)
	}

	s.importJobs = []model.ImportJob{
		{ID: 1, Filename: "current.csv", Status: "succeeded", CreatedAt: now.Add(-8 * time.Minute)},
		{ID: 2, Filename: "old.csv", Status: "failed", CreatedAt: now.Add(-2 * time.Hour)},
	}
	if jobs := s.ImportJobsFiltered("succeeded", &start, &end); len(jobs) != 1 || jobs[0].ID != 1 {
		t.Fatalf("import job filters were ignored: %+v", jobs)
	}

	started := now.Add(-7 * time.Minute)
	s.runs = []model.AggregationRun{
		{ID: 1, TaskName: "traffic_window_aggregation", WindowType: "5m", WindowEnd: now.Add(-6 * time.Minute), Status: "succeeded", StartedAt: &started},
		{ID: 2, TaskName: "other_task", WindowType: "5m", WindowEnd: now.Add(-6 * time.Minute), Status: "failed", StartedAt: &started},
		{ID: 3, TaskName: "traffic_window_aggregation", WindowType: "5m", WindowEnd: now.Add(-2 * time.Hour), Status: "succeeded", StartedAt: ptr(now.Add(-2 * time.Hour))},
	}
	if runs := s.RunsFiltered("traffic_window_aggregation", "succeeded", &start, &end); len(runs) != 1 || runs[0].ID != 1 {
		t.Fatalf("aggregation run filters were ignored: %+v", runs)
	}

	s.histories = []model.AlertHistory{
		{ID: 1, AlertID: 1, FromStatus: "new", ToStatus: "acknowledged", CreatedAt: now.Add(-6 * time.Minute)},
		{ID: 2, AlertID: 2, FromStatus: "new", ToStatus: "resolved", CreatedAt: now.Add(-2 * time.Hour)},
	}
	if histories := s.HistoriesFiltered(&start, &end); len(histories) != 1 || histories[0].ID != 1 {
		t.Fatalf("history time filter was ignored: %+v", histories)
	}
}

func TestRegionFiltersDashboardMetricsAndAlerts(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", "")
	s := New()
	windowStart := time.Now().UTC().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	for _, event := range []model.Event{
		{ID: "region-a", IntersectionID: "A-101", EventTime: windowStart.Add(time.Minute), VehicleCount: 12, AvgSpeed: 80, Source: "sensor"},
		{ID: "region-b", IntersectionID: "B-118", EventTime: windowStart.Add(2 * time.Minute), VehicleCount: 25, AvgSpeed: 20, Source: "sensor"},
	} {
		if _, inserted := s.AddEvent(event); !inserted {
			t.Fatalf("event %s was not inserted", event.ID)
		}
	}

	if got := s.OverviewFiltered("  空港片区 "); got.TotalVehicles != 25 || got.Hotspot.IntersectionID != "B-118" {
		t.Fatalf("overview did not filter by normalized region: %+v", got)
	}
	trend := s.TrendFiltered(model.TrendQuery{Metric: "vehicles", Interval: "5m", Region: "空港片区", StartTime: &windowStart, EndTime: timePtr(windowStart.Add(5 * time.Minute))})
	if len(trend.Points) != 1 || trend.Points[0].TotalVehicles != 25 {
		t.Fatalf("trend did not filter by region: %+v", trend.Points)
	}
	if got := s.TopIntersectionsFiltered(0, nil, nil, "空港片区"); len(got) != 1 || got[0].IntersectionID != "B-118" || got[0].Rank != 1 {
		t.Fatalf("ranking did not filter and rerank by region: %+v", got)
	}
	s.alerts = []model.Alert{
		{ID: 1, IntersectionID: "A-101", Level: "warning", Status: "new", TriggeredAt: windowStart},
		{ID: 2, IntersectionID: "B-118", Level: "critical", Status: "new", TriggeredAt: windowStart},
	}
	if got := s.ListAlertsFiltered("all", "all", nil, nil, "空港片区"); len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("alerts did not filter by region: %+v", got)
	}
	regions := s.Regions()
	if len(regions) != 10 || !slices.Contains(regions, "中心城区") || !slices.Contains(regions, "空港片区") {
		t.Fatalf("region list is not distinct and complete: %+v", regions)
	}
}

func timePtr(value time.Time) *time.Time { return &value }

func TestAlertActionCustomMetadataSurvivesPersistence(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	path := t.TempDir() + "/alert-action.db"
	first := New(path)
	first.seedAlerts(time.Now().UTC())
	alert, err := first.UpdateAlertAction(1, "acknowledged", model.AlertAction{Operator: "测试值班员", Comment: "已派员核查"})
	if err != nil || alert.Status != "acknowledged" {
		t.Fatalf("unexpected alert update: alert=%+v err=%v", alert, err)
	}
	history := first.Histories()[len(first.Histories())-1]
	if history.Operator != "测试值班员" || history.Comment != "已派员核查" {
		t.Fatalf("custom action metadata was not stored: %+v", history)
	}
	defaulted, err := first.UpdateAlertAction(1, "resolved", model.AlertAction{})
	if err != nil || defaulted.Status != "resolved" {
		t.Fatalf("unexpected default resolve: alert=%+v err=%v", defaulted, err)
	}
	history = first.Histories()[len(first.Histories())-1]
	if history.Operator != "当前值班员" || history.Comment == "" {
		t.Fatalf("default action metadata is missing: %+v", history)
	}
	second := New(path)
	restored := second.Histories()
	if len(restored) < 2 || restored[len(restored)-2].Comment != "已派员核查" || restored[len(restored)-1].Operator != "当前值班员" {
		t.Fatalf("custom and default action metadata did not survive restart: %+v", restored)
	}
}

func TestRuntimeMetricsSeparateTrafficFromDashboardAndRejectedEvents(t *testing.T) {
	metrics := New()
	metrics.RecordRequest("/api/traffic/events", http.StatusCreated, 12*time.Millisecond)
	metrics.RecordRequest("/api/dashboard/overview", http.StatusOK, 40*time.Millisecond)
	metrics.RecordRequest("/api/dashboard/overview", http.StatusBadRequest, 20*time.Millisecond)
	metrics.RecordRejectedEvent()

	status := metrics.DataStatus()
	if status.RequestCount != 3 || status.RequestErrors != 1 {
		t.Fatalf("request metrics are incorrect: %+v", status)
	}
	if status.DashboardRequests != 2 || status.DashboardLatencyMs != 30 {
		t.Fatalf("dashboard latency metrics are incorrect: %+v", status)
	}
	if status.EventRejected != 1 || status.LastRequestAt == nil {
		t.Fatalf("rejected event or last request metric is missing: %+v", status)
	}
}
