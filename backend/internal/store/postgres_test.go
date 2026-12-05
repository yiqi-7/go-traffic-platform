package store

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"traffic-platform/internal/model"
)

var (
	postgresOnce sync.Once
	postgresRun  *embeddedpostgres.EmbeddedPostgres
	postgresURL  string
	postgresErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if postgresRun != nil {
		_ = postgresRun.Stop()
	}
	os.Exit(code)
}

func testPostgresURL(t *testing.T) string {
	t.Helper()
	if os.Getenv("SKIP_POSTGRES_INTEGRATION") == "1" {
		t.Skip("SKIP_POSTGRES_INTEGRATION=1")
	}
	postgresOnce.Do(func() {
		port := uint32(55439)
		root, err := os.MkdirTemp("", "traffic-pg-*")
		if err != nil {
			postgresErr = err
			return
		}
		logPath := filepath.Join(root, "postgres.log")
		logFile, err := os.Create(logPath)
		if err != nil {
			postgresErr = err
			return
		}
		config := embeddedpostgres.DefaultConfig().
			Version(embeddedpostgres.V16).
			Port(port).
			Username("traffic_test").
			Password("traffic_test").
			Database("traffic_test").
			RuntimePath(filepath.Join(root, "runtime")).
			DataPath(filepath.Join(root, "data")).
			CachePath(filepath.Join(os.TempDir(), "embedded-postgres-cache")).
			StartTimeout(60 * time.Second).
			Logger(logFile)
		postgresRun = embeddedpostgres.NewDatabase(config)
		if err := postgresRun.Start(); err != nil {
			postgresErr = fmt.Errorf("start embedded postgres: %w", err)
			_ = logFile.Close()
			return
		}
		postgresURL = config.GetConnectionURL()
		logFile.Close()
	})
	if postgresErr != nil {
		t.Fatalf("%v", postgresErr)
	}
	return postgresURL
}

func TestPostgresIntegrationPersistenceAndIdempotency(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	testPostgresURL(t)
	dsn := fmt.Sprintf("%s?sslmode=disable", strings.TrimSpace(postgresURL))
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Isolate this test's tables from other integration tests.
	if _, err := db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}

	first, err := Open("", dsn)
	if err != nil {
		t.Fatal(err)
	}
	first.seedAlerts(time.Now().UTC())
	now := time.Now().UTC().Truncate(time.Minute)
	event := model.Event{ID: "sensor-001", IntersectionID: "A-101", EventTime: now, VehicleCount: 18, AvgSpeed: 26.5, Source: "sensor", WindowSeconds: 300, MeasurementKind: "rate"}
	if _, inserted := first.AddEvent(event); !inserted {
		t.Fatal("first event must be inserted")
	}
	if _, inserted := first.AddEvent(event); inserted {
		t.Fatal("duplicate source event must be ignored")
	}
	job := first.StartImport("integration.csv")
	csvData := "intersection_id,event_time,vehicle_count,avg_speed,source\n" +
		"A-101," + now.Format(time.RFC3339) + ",20,30,csv-test\n" +
		"UNKNOWN," + now.Format(time.RFC3339) + ",8,12,csv-test\n"
	imported := first.ImportCSV(job.ID, bytes.NewBufferString(csvData))
	if imported.Status != "partially_failed" {
		t.Fatalf("expected partially_failed import, got %+v", imported)
	}
	if _, err := first.UpdateAlert(1, "acknowledged"); err != nil {
		t.Fatal(err)
	}
	first.RunAggregation()
	statusBefore := first.DataStatus()
	if statusBefore.Storage != "PostgreSQL" || !statusBefore.Persistent {
		t.Fatalf("bad storage status: %+v", statusBefore)
	}

	second, err := Open("", dsn)
	if err != nil {
		t.Fatal(err)
	}
	statusAfter := second.DataStatus()
	if statusAfter.Storage != "PostgreSQL" || statusAfter.TotalEvents != 2 {
		t.Fatalf("postgres records were not restored: %+v", statusAfter)
	}
	for _, restored := range second.events {
		if restored.ID == event.ID && (restored.WindowSeconds != event.WindowSeconds || restored.MeasurementKind != event.MeasurementKind) {
			t.Fatalf("observation window metadata was lost after restart: %+v", restored)
		}
	}
	if statusAfter.ImportTotal == 0 || statusAfter.AggregationRuns == 0 {
		t.Fatalf("operational records were not restored: %+v", statusAfter)
	}
	if alerts := second.ListAlerts("all", "all"); len(alerts) == 0 || alerts[0].Status == "" {
		t.Fatalf("alert state was not restored: %+v", alerts)
	}
	if restored, ok := second.ImportJob(job.ID); !ok || restored.Status != "partially_failed" {
		t.Fatalf("import job was not restored: %+v", restored)
	}
	if errors, ok := second.ImportErrors(job.ID); !ok || len(errors) != 1 {
		t.Fatalf("import errors were not restored: %+v", errors)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM traffic_agg_5m`).Scan(&count); err != nil || count == 0 {
		t.Fatalf("5m aggregates were not written: count=%d err=%v", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM raw_traffic_events WHERE source='sensor' AND source_event_id='sensor-001'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("event idempotency was not persisted: count=%d err=%v", count, err)
	}
	raw := event
	raw.VehicleCount = 21
	raw.AvgSpeed = 33
	raw.MeasurementKind = "raw"
	second.AddEvents([]model.Event{raw})
	third, err := Open("", dsn)
	if err != nil {
		t.Fatal(err)
	}
	assertRaw := func(s *Store) {
		t.Helper()
		for _, restored := range s.events {
			if restored.ID == raw.ID && restored.Source == raw.Source {
				if restored.VehicleCount != 21 || restored.AvgSpeed != 33 || restored.WindowSeconds != 300 || restored.MeasurementKind != "raw" {
					t.Fatalf("authoritative raw upgrade was not retained: %+v", restored)
				}
				return
			}
		}
		t.Fatal("raw event missing after restart")
	}
	assertRaw(third)
	conflictingRaw := raw
	conflictingRaw.VehicleCount = 999
	conflictingRaw.AvgSpeed = 1
	third.AddEvents([]model.Event{conflictingRaw})
	fourth, err := Open("", dsn)
	if err != nil {
		t.Fatal(err)
	}
	assertRaw(fourth)
}

func TestPostgresIntegrationDemoDisabledEmptyDatabase(t *testing.T) {
	testPostgresURL(t)
	dsn := fmt.Sprintf("%s?sslmode=disable", strings.TrimSpace(postgresURL))
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEMO_DATA", "false")
	first, err := Open("", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if first.DataStatus().DemoEnabled {
		t.Fatal("demo data should be disabled")
	}
	if first.DataStatus().TotalEvents != 0 {
		t.Fatal("empty real-data database must not be seeded")
	}
	if first.GenerateDemoEvents(time.Now().UTC()) != 0 {
		t.Fatal("demo generation must remain disabled")
	}
	second, err := Open("", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if second.DataStatus().DemoEnabled {
		t.Fatal("disabled demo setting must survive restart")
	}
}

func TestPostgresTransactionFailureRetriesWithoutStaleCache(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	testPostgresURL(t)
	dsn := fmt.Sprintf("%s?sslmode=disable", strings.TrimSpace(postgresURL))
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	s, err := Open("", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE FUNCTION reject_demo_setting() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'forced transaction failure';
		END;
		$$;
		CREATE TRIGGER fail_demo_setting
		BEFORE INSERT OR UPDATE ON platform_settings
		FOR EACH ROW EXECUTE FUNCTION reject_demo_setting();
	`); err != nil {
		t.Fatal(err)
	}

	event := model.Event{ID: "retry-001", IntersectionID: "A-101", EventTime: time.Now().UTC().Truncate(time.Minute), VehicleCount: 17, AvgSpeed: 28, Source: "sensor"}
	if _, inserted := s.AddEvent(event); !inserted {
		t.Fatal("event should be accepted into memory before persistence")
	}
	if _, cached := s.pgSyncedEvents[eventKey(event)]; cached {
		t.Fatal("event cache must not advance before the transaction commits")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM raw_traffic_events WHERE source_event_id='retry-001'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed transaction must roll back the event, got %d rows", count)
	}

	if _, err := db.Exec(`DROP TRIGGER fail_demo_setting ON platform_settings; DROP FUNCTION reject_demo_setting()`); err != nil {
		t.Fatal(err)
	}
	if err := s.persistLockedErr(); err != nil {
		t.Fatal(err)
	}
	if _, cached := s.pgSyncedEvents[eventKey(event)]; !cached {
		t.Fatal("event cache should advance only after the successful retry commits")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM raw_traffic_events WHERE source='sensor' AND source_event_id='retry-001'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("retry must insert the event exactly once, got %d", count)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM traffic_agg_5m`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("retry must also write aggregate rows that were rolled back")
	}
}

func TestPostgresMigrationDraftMatchesRuntimeSchema(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	testPostgresURL(t)
	dsn := fmt.Sprintf("%s?sslmode=disable", strings.TrimSpace(postgresURL))
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "001_init.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(migration)); err != nil {
		t.Fatalf("migration draft must execute: %v", err)
	}
	if _, err := Open("", dsn); err != nil {
		t.Fatal(err)
	}
	required := map[string][]string{
		"raw_traffic_events":    {"window_seconds", "measurement_kind"},
		"alerts":                {"intersection_name"},
		"import_jobs":           {"progress", "error_message"},
		"aggregation_task_runs": {"duration_ms"},
		"platform_settings":     {"setting_key", "payload", "updated_at"},
	}
	for table, columns := range required {
		for _, column := range columns {
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2`, table, column).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 1 {
				t.Fatalf("migration is missing %s.%s", table, column)
			}
		}
	}
}
