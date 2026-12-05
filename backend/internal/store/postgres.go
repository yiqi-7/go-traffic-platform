package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/lib/pq"

	"traffic-platform/internal/model"
)

const postgresSchema = `
CREATE TABLE IF NOT EXISTS raw_traffic_events (
    id BIGSERIAL PRIMARY KEY,
    source_event_id TEXT,
    intersection_id TEXT NOT NULL,
    event_time TIMESTAMPTZ NOT NULL,
    vehicle_count INTEGER NOT NULL CHECK (vehicle_count >= 0),
    avg_speed NUMERIC(10, 2) CHECK (avg_speed >= 0),
    source TEXT NOT NULL,
    window_seconds INTEGER NOT NULL DEFAULT 0,
    measurement_kind TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_raw_events_intersection_time ON raw_traffic_events (intersection_id, event_time);
CREATE UNIQUE INDEX IF NOT EXISTS uq_raw_events_source_event ON raw_traffic_events (source, source_event_id) WHERE source_event_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS traffic_agg_1m (
    id BIGSERIAL PRIMARY KEY, intersection_id TEXT NOT NULL, window_start TIMESTAMPTZ NOT NULL,
    total_vehicles BIGINT NOT NULL DEFAULT 0, avg_speed NUMERIC(10, 2), congestion_index NUMERIC(10, 2),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (intersection_id, window_start)
);
CREATE TABLE IF NOT EXISTS traffic_agg_5m (
    id BIGSERIAL PRIMARY KEY, intersection_id TEXT NOT NULL, window_start TIMESTAMPTZ NOT NULL,
    total_vehicles BIGINT NOT NULL DEFAULT 0, avg_speed NUMERIC(10, 2), congestion_index NUMERIC(10, 2),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (intersection_id, window_start)
);
CREATE TABLE IF NOT EXISTS alerts (
    id BIGSERIAL PRIMARY KEY, intersection_id TEXT NOT NULL, level TEXT NOT NULL, rule_code TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'acknowledged', 'resolved')),
    dedup_key TEXT, message TEXT, first_triggered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_triggered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), acknowledged_at TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_alerts_status_created ON alerts (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_alerts_intersection_created ON alerts (intersection_id, created_at DESC);
CREATE TABLE IF NOT EXISTS import_jobs (
    id BIGSERIAL PRIMARY KEY, filename TEXT NOT NULL, status TEXT NOT NULL,
    total_rows INTEGER NOT NULL DEFAULT 0, success_rows INTEGER NOT NULL DEFAULT 0,
    failed_rows INTEGER NOT NULL DEFAULT 0, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_import_jobs_created ON import_jobs (created_at DESC);
CREATE TABLE IF NOT EXISTS import_job_errors (
    id BIGSERIAL PRIMARY KEY, import_job_id BIGINT NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
    row_number INTEGER NOT NULL, raw_content TEXT, error_message TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS aggregation_task_runs (
    id BIGSERIAL PRIMARY KEY, task_name TEXT NOT NULL, window_type TEXT NOT NULL,
    window_start TIMESTAMPTZ, window_end TIMESTAMPTZ,
    status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    processed_rows BIGINT NOT NULL DEFAULT 0, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ, error_message TEXT
);
CREATE INDEX IF NOT EXISTS idx_aggregation_runs_started ON aggregation_task_runs (started_at DESC);
CREATE TABLE IF NOT EXISTS alert_histories (
    id BIGSERIAL PRIMARY KEY, alert_id BIGINT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    from_status TEXT, to_status TEXT NOT NULL, operator TEXT, comment TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE TABLE IF NOT EXISTS platform_settings (
    setting_key TEXT PRIMARY KEY, payload JSONB NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
`

// These statements upgrade databases created from the earlier migration draft.
var postgresMigrations = []string{
	`ALTER TABLE raw_traffic_events ADD COLUMN IF NOT EXISTS window_seconds INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE raw_traffic_events ADD COLUMN IF NOT EXISTS measurement_kind TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE alerts ADD COLUMN IF NOT EXISTS intersection_name TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE import_jobs ADD COLUMN IF NOT EXISTS progress INTEGER NOT NULL DEFAULT 0`,
	`ALTER TABLE import_jobs ADD COLUMN IF NOT EXISTS error_message TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE aggregation_task_runs ADD COLUMN IF NOT EXISTS duration_ms BIGINT NOT NULL DEFAULT 0`,
}

func (s *Store) ensurePostgresSchema() error {
	if s.db == nil {
		return nil
	}
	if _, err := s.db.Exec(postgresSchema); err != nil {
		return err
	}
	for _, statement := range postgresMigrations {
		if _, err := s.db.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) loadPostgres() bool {
	if s.db == nil {
		return false
	}
	if err := s.loadPostgresEvents(); err != nil {
		s.persistenceErr = err.Error()
		return false
	}
	if len(s.events) == 0 {
		// An empty database is not an error, including when DEMO_DATA=false.
		// Let the caller seed it once and persist the resulting setting.
		s.loadPostgresOperationalRecords()
		s.loadPostgresAggregates()
		return false
	}
	if err := s.loadPostgresOperationalRecords(); err != nil {
		s.persistenceErr = err.Error()
		return false
	}
	s.loadPostgresAggregates()
	return true
}

func (s *Store) loadPostgresEvents() error {
	rows, err := s.db.Query(`SELECT COALESCE(source_event_id, ''), intersection_id, event_time, vehicle_count, COALESCE(avg_speed, 0), source, window_seconds, measurement_kind FROM raw_traffic_events ORDER BY event_time, id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	s.events = nil
	s.pgSyncedEvents = make(map[string]struct{})
	for rows.Next() {
		var item model.Event
		if err := rows.Scan(&item.ID, &item.IntersectionID, &item.EventTime, &item.VehicleCount, &item.AvgSpeed, &item.Source, &item.WindowSeconds, &item.MeasurementKind); err != nil {
			return err
		}
		s.events = append(s.events, item)
		s.pgSyncedEvents[eventKey(item)] = struct{}{}
	}
	return rows.Err()
}

func (s *Store) loadPostgresOperationalRecords() error {
	alerts, err := s.db.Query(`SELECT id, intersection_id, intersection_name, level, rule_code, status, COALESCE(message, ''), first_triggered_at, resolved_at FROM alerts ORDER BY first_triggered_at DESC, id DESC`)
	if err != nil {
		return err
	}
	for alerts.Next() {
		var item model.Alert
		var resolvedAt sql.NullTime
		if err := alerts.Scan(&item.ID, &item.IntersectionID, &item.IntersectionName, &item.Level, &item.RuleCode, &item.Status, &item.Message, &item.TriggeredAt, &resolvedAt); err != nil {
			alerts.Close()
			return err
		}
		if resolvedAt.Valid {
			item.ResolvedAt = &resolvedAt.Time
		}
		s.alerts = append(s.alerts, item)
	}
	if err := alerts.Err(); err != nil {
		alerts.Close()
		return err
	}
	alerts.Close()

	histories, err := s.db.Query(`SELECT id, alert_id, COALESCE(from_status, ''), to_status, COALESCE(operator, ''), COALESCE(comment, ''), created_at FROM alert_histories ORDER BY created_at, id`)
	if err != nil {
		return err
	}
	for histories.Next() {
		var item model.AlertHistory
		if err := histories.Scan(&item.ID, &item.AlertID, &item.FromStatus, &item.ToStatus, &item.Operator, &item.Comment, &item.CreatedAt); err != nil {
			histories.Close()
			return err
		}
		s.histories = append(s.histories, item)
	}
	if err := histories.Err(); err != nil {
		histories.Close()
		return err
	}
	histories.Close()

	jobs, err := s.db.Query(`SELECT id, filename, status, total_rows, success_rows, failed_rows, progress, error_message, created_at, started_at, completed_at FROM import_jobs ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return err
	}
	for jobs.Next() {
		var item model.ImportJob
		var started, completed sql.NullTime
		if err := jobs.Scan(&item.ID, &item.Filename, &item.Status, &item.TotalRows, &item.SuccessRows, &item.FailedRows, &item.Progress, &item.ErrorMessage, &item.CreatedAt, &started, &completed); err != nil {
			jobs.Close()
			return err
		}
		if started.Valid {
			item.StartedAt = &started.Time
		}
		if completed.Valid {
			item.CompletedAt = &completed.Time
		}
		s.importJobs = append(s.importJobs, item)
	}
	if err := jobs.Err(); err != nil {
		jobs.Close()
		return err
	}
	jobs.Close()

	errors, err := s.db.Query(`SELECT import_job_id, row_number, COALESCE(raw_content, ''), error_message FROM import_job_errors ORDER BY import_job_id DESC, row_number, id`)
	if err != nil {
		return err
	}
	errorsByJob := make(map[int][]model.ImportError)
	for errors.Next() {
		var jobID int
		var item model.ImportError
		if err := errors.Scan(&jobID, &item.RowNumber, &item.RawContent, &item.Message); err != nil {
			errors.Close()
			return err
		}
		errorsByJob[jobID] = append(errorsByJob[jobID], item)
	}
	if err := errors.Err(); err != nil {
		errors.Close()
		return err
	}
	errors.Close()
	for index := range s.importJobs {
		s.importJobs[index].Errors = errorsByJob[s.importJobs[index].ID]
	}

	runs, err := s.db.Query(`SELECT id, task_name, window_type, window_start, window_end, status, processed_rows, started_at, completed_at, duration_ms, COALESCE(error_message, '') FROM aggregation_task_runs ORDER BY COALESCE(started_at, created_at) DESC, id DESC`)
	if err != nil {
		return err
	}
	defer runs.Close()
	for runs.Next() {
		var item model.AggregationRun
		var started, completed sql.NullTime
		if err := runs.Scan(&item.ID, &item.TaskName, &item.WindowType, &item.WindowStart, &item.WindowEnd, &item.Status, &item.ProcessedRows, &started, &completed, &item.DurationMs, &item.ErrorMessage); err != nil {
			return err
		}
		if started.Valid {
			item.StartedAt = &started.Time
		}
		if completed.Valid {
			item.CompletedAt = &completed.Time
		}
		s.runs = append(s.runs, item)
	}
	if err := runs.Err(); err != nil {
		return err
	}

	var bucketRaw, demoRaw []byte
	_ = s.db.QueryRow(`SELECT payload FROM platform_settings WHERE setting_key = 'demo_last_bucket'`).Scan(&bucketRaw)
	if len(bucketRaw) > 0 {
		_ = json.Unmarshal(bucketRaw, &s.demoLastBucket)
	}
	_ = s.db.QueryRow(`SELECT payload FROM platform_settings WHERE setting_key = 'demo_enabled'`).Scan(&demoRaw)
	if len(demoRaw) > 0 {
		_ = json.Unmarshal(demoRaw, &s.demoEnabled)
	}
	if isFalse(os.Getenv("DEMO_DATA")) || s.activeMetricSource != "" {
		s.demoEnabled = false
	}
	var locationsRaw []byte
	_ = s.db.QueryRow(`SELECT payload FROM platform_settings WHERE setting_key = 'intersections'`).Scan(&locationsRaw)
	if len(locationsRaw) > 0 {
		_ = json.Unmarshal(locationsRaw, &s.intersections)
	}
	return nil
}

func (s *Store) loadPostgresAggregates() {
	s.aggregates1m = make(map[string][]model.AggregatePoint)
	s.aggregates = make(map[string][]model.AggregatePoint)
	s.pgSyncedAgg1m = make(map[string]string)
	s.pgSyncedAgg5m = make(map[string]string)
	load := func(table string, target map[string][]model.AggregatePoint, cache map[string]string) {
		rows, err := s.db.Query(`SELECT intersection_id, window_start, total_vehicles, COALESCE(avg_speed, 0), COALESCE(congestion_index, 0) FROM ` + table + ` ORDER BY intersection_id, window_start`)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var point model.AggregatePoint
			if err := rows.Scan(&id, &point.WindowStart, &point.TotalVehicles, &point.AvgSpeed, &point.CongestionIndex); err != nil {
				return
			}
			target[id] = append(target[id], point)
			cache[aggregateKey(id, point)] = aggregateSignature(point)
		}
	}
	load("traffic_agg_1m", s.aggregates1m, s.pgSyncedAgg1m)
	load("traffic_agg_5m", s.aggregates, s.pgSyncedAgg5m)
}

func (s *Store) persistPostgres() error {
	if s.db == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.pgSyncedEvents == nil {
		s.pgSyncedEvents = make(map[string]struct{})
	}
	newEvents := make([]model.Event, 0)
	for _, event := range s.events {
		key := eventKey(event)
		if _, exists := s.pgSyncedEvents[key]; exists {
			continue
		}
		newEvents = append(newEvents, event)
	}
	if err := copyEvents(tx, newEvents); err != nil {
		return err
	}
	if s.pgSyncedAgg1m == nil {
		s.pgSyncedAgg1m = make(map[string]string)
	}
	if s.pgSyncedAgg5m == nil {
		s.pgSyncedAgg5m = make(map[string]string)
	}
	if err := s.persistPostgresAggregates(tx, "traffic_agg_1m", s.aggregates1m, s.pgSyncedAgg1m); err != nil {
		return err
	}
	if err := s.persistPostgresAggregates(tx, "traffic_agg_5m", s.aggregates, s.pgSyncedAgg5m); err != nil {
		return err
	}
	for _, alert := range s.alerts {
		if _, err := tx.Exec(`INSERT INTO alerts(id,intersection_id,intersection_name,level,rule_code,status,message,first_triggered_at,last_triggered_at,resolved_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8,$9) ON CONFLICT(id) DO UPDATE SET intersection_name=excluded.intersection_name,level=excluded.level,rule_code=excluded.rule_code,status=excluded.status,message=excluded.message,first_triggered_at=excluded.first_triggered_at,last_triggered_at=excluded.last_triggered_at,resolved_at=excluded.resolved_at`, alert.ID, alert.IntersectionID, alert.IntersectionName, alert.Level, alert.RuleCode, alert.Status, alert.Message, alert.TriggeredAt, alert.ResolvedAt); err != nil {
			return err
		}
	}
	for _, history := range s.histories {
		if _, err := tx.Exec(`INSERT INTO alert_histories(id,alert_id,from_status,to_status,operator,comment,created_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(id) DO NOTHING`, history.ID, history.AlertID, history.FromStatus, history.ToStatus, history.Operator, history.Comment, history.CreatedAt); err != nil {
			return err
		}
	}
	for _, job := range s.importJobs {
		if _, err := tx.Exec(`INSERT INTO import_jobs(id,filename,status,total_rows,success_rows,failed_rows,progress,error_message,created_at,started_at,completed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT(id) DO UPDATE SET filename=excluded.filename,status=excluded.status,total_rows=excluded.total_rows,success_rows=excluded.success_rows,failed_rows=excluded.failed_rows,progress=excluded.progress,error_message=excluded.error_message,started_at=excluded.started_at,completed_at=excluded.completed_at`, job.ID, job.Filename, job.Status, job.TotalRows, job.SuccessRows, job.FailedRows, job.Progress, job.ErrorMessage, job.CreatedAt, job.StartedAt, job.CompletedAt); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM import_job_errors`); err != nil {
		return err
	}
	for _, job := range s.importJobs {
		for _, item := range job.Errors {
			if _, err := tx.Exec(`INSERT INTO import_job_errors(import_job_id,row_number,raw_content,error_message) VALUES($1,$2,$3,$4)`, job.ID, item.RowNumber, item.RawContent, item.Message); err != nil {
				return err
			}
		}
	}
	for _, run := range s.runs {
		if _, err := tx.Exec(`INSERT INTO aggregation_task_runs(id,task_name,window_type,window_start,window_end,status,processed_rows,started_at,completed_at,duration_ms,error_message) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT(id) DO UPDATE SET status=excluded.status,processed_rows=excluded.processed_rows,completed_at=excluded.completed_at,duration_ms=excluded.duration_ms,error_message=excluded.error_message`, run.ID, run.TaskName, run.WindowType, run.WindowStart, run.WindowEnd, run.Status, run.ProcessedRows, run.StartedAt, run.CompletedAt, run.DurationMs, run.ErrorMessage); err != nil {
			return err
		}
	}
	if err := setJSONSetting(tx, "demo_last_bucket", s.demoLastBucket); err != nil {
		return err
	}
	if err := setJSONSetting(tx, "demo_enabled", s.demoEnabled); err != nil {
		return err
	}
	if err := setJSONSetting(tx, "intersections", s.intersections); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Cache changes only after the transaction commits. Updating these maps
	// earlier makes a failed transaction look successfully synchronized and
	// causes subsequent retries to skip rows that were rolled back.
	s.rebuildPostgresSyncCachesLocked()
	return nil
}

func (s *Store) persistPostgresAggregates(tx *sql.Tx, table string, aggregates map[string][]model.AggregatePoint, cache map[string]string) error {
	type row struct {
		intersectionID string
		point          model.AggregatePoint
	}
	pending := make([]row, 0, 512)
	for intersectionID, points := range aggregates {
		for _, point := range points {
			key := aggregateKey(intersectionID, point)
			sig := aggregateSignature(point)
			if cache[key] == sig {
				continue
			}
			pending = append(pending, row{intersectionID: intersectionID, point: point})
		}
	}
	const batchSize = 500
	for start := 0; start < len(pending); start += batchSize {
		end := start + batchSize
		if end > len(pending) {
			end = len(pending)
		}
		batch := pending[start:end]
		placeholders := make([]string, 0, len(batch))
		args := make([]any, 0, len(batch)*5)
		for index, item := range batch {
			placeholders = append(placeholders, fmt.Sprintf("($%d,$%d,$%d,$%d,$%d)", index*5+1, index*5+2, index*5+3, index*5+4, index*5+5))
			args = append(args, item.intersectionID, item.point.WindowStart, item.point.TotalVehicles, item.point.AvgSpeed, item.point.CongestionIndex)
		}
		statement := `INSERT INTO ` + table + `(intersection_id,window_start,total_vehicles,avg_speed,congestion_index) VALUES` + strings.Join(placeholders, ",") + ` ON CONFLICT(intersection_id,window_start) DO UPDATE SET total_vehicles=excluded.total_vehicles,avg_speed=excluded.avg_speed,congestion_index=excluded.congestion_index,updated_at=NOW()`
		if _, err := tx.Exec(statement, args...); err != nil {
			return err
		}
	}
	return nil
}

func copyEvents(tx *sql.Tx, events []model.Event) error {
	if len(events) == 0 {
		return nil
	}
	// COPY cannot use ON CONFLICT. Load the batch into a transaction-local
	// staging table first so a retry remains idempotent even if the source
	// cache is stale after an interrupted write.
	if _, err := tx.Exec(`CREATE TEMP TABLE traffic_events_stage (
		source_event_id TEXT,
		intersection_id TEXT,
		event_time TIMESTAMPTZ,
		vehicle_count INTEGER,
		avg_speed NUMERIC(10, 2),
		source TEXT,
		window_seconds INTEGER,
		measurement_kind TEXT
	) ON COMMIT DROP`); err != nil {
		return err
	}
	statement, err := tx.Prepare(pq.CopyIn("traffic_events_stage", "source_event_id", "intersection_id", "event_time", "vehicle_count", "avg_speed", "source", "window_seconds", "measurement_kind"))
	if err != nil {
		return err
	}
	for _, event := range events {
		if _, err := statement.Exec(event.ID, event.IntersectionID, event.EventTime, event.VehicleCount, event.AvgSpeed, event.Source, event.WindowSeconds, event.MeasurementKind); err != nil {
			_ = statement.Close()
			return err
		}
	}
	if _, err := statement.Exec(); err != nil {
		_ = statement.Close()
		return err
	}
	if err := statement.Close(); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO raw_traffic_events(source_event_id,intersection_id,event_time,vehicle_count,avg_speed,source,window_seconds,measurement_kind)
		SELECT NULLIF(source_event_id,''),intersection_id,event_time,vehicle_count,avg_speed,source,window_seconds,measurement_kind FROM traffic_events_stage
		ON CONFLICT (source, source_event_id) WHERE source_event_id IS NOT NULL DO UPDATE SET
			vehicle_count=EXCLUDED.vehicle_count,
			avg_speed=EXCLUDED.avg_speed,
			window_seconds=EXCLUDED.window_seconds,
			measurement_kind=EXCLUDED.measurement_kind
		WHERE EXCLUDED.measurement_kind='raw' AND raw_traffic_events.measurement_kind <> 'raw'`)
	return err
}

func (s *Store) rebuildPostgresSyncCachesLocked() {
	s.pgSyncedEvents = make(map[string]struct{}, len(s.events))
	for _, event := range s.events {
		s.pgSyncedEvents[eventKey(event)] = struct{}{}
	}
	s.pgSyncedAgg1m = make(map[string]string, len(s.aggregates1m))
	for intersectionID, points := range s.aggregates1m {
		for _, point := range points {
			s.pgSyncedAgg1m[aggregateKey(intersectionID, point)] = aggregateSignature(point)
		}
	}
	s.pgSyncedAgg5m = make(map[string]string, len(s.aggregates))
	for intersectionID, points := range s.aggregates {
		for _, point := range points {
			s.pgSyncedAgg5m[aggregateKey(intersectionID, point)] = aggregateSignature(point)
		}
	}
}

func setJSONSetting(tx *sql.Tx, key string, value any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO platform_settings(setting_key,payload) VALUES($1,$2) ON CONFLICT(setting_key) DO UPDATE SET payload=excluded.payload,updated_at=NOW()`, key, payload)
	return err
}

func eventKey(event model.Event) string { return event.Source + "|" + event.ID }
func aggregateKey(id string, point model.AggregatePoint) string {
	return id + "|" + point.WindowStart.UTC().Format(time.RFC3339Nano)
}
func aggregateSignature(point model.AggregatePoint) string {
	return fmt.Sprintf("%d|%.3f|%.3f", point.TotalVehicles, point.AvgSpeed, point.CongestionIndex)
}
