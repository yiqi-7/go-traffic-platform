-- PostgreSQL schema draft for the confirmed MVP boundary.
-- Metric formulas and alert thresholds remain product decisions; see docs/assumptions.md.

CREATE TABLE IF NOT EXISTS raw_traffic_events (
    id BIGSERIAL PRIMARY KEY,
    source_event_id TEXT,
    intersection_id TEXT NOT NULL,
    event_time TIMESTAMPTZ NOT NULL,
    vehicle_count INTEGER NOT NULL CHECK (vehicle_count >= 0),
    avg_speed NUMERIC(10, 2) CHECK (avg_speed >= 0),
    source TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_raw_events_intersection_time
    ON raw_traffic_events (intersection_id, event_time);

CREATE UNIQUE INDEX IF NOT EXISTS uq_raw_events_source_event
    ON raw_traffic_events (source, source_event_id)
    WHERE source_event_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS traffic_agg_1m (
    id BIGSERIAL PRIMARY KEY,
    intersection_id TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    total_vehicles BIGINT NOT NULL DEFAULT 0,
    avg_speed NUMERIC(10, 2),
    congestion_index NUMERIC(10, 2),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (intersection_id, window_start)
);

CREATE TABLE IF NOT EXISTS traffic_agg_5m (
    id BIGSERIAL PRIMARY KEY,
    intersection_id TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    total_vehicles BIGINT NOT NULL DEFAULT 0,
    avg_speed NUMERIC(10, 2),
    congestion_index NUMERIC(10, 2),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (intersection_id, window_start)
);

CREATE TABLE IF NOT EXISTS alerts (
    id BIGSERIAL PRIMARY KEY,
    intersection_id TEXT NOT NULL,
    intersection_name TEXT NOT NULL DEFAULT '',
    level TEXT NOT NULL,
    rule_code TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'new'
        CHECK (status IN ('new', 'acknowledged', 'resolved')),
    dedup_key TEXT,
    message TEXT,
    first_triggered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_triggered_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    acknowledged_at TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_alerts_status_created
    ON alerts (status, created_at DESC);

CREATE TABLE IF NOT EXISTS import_jobs (
    id BIGSERIAL PRIMARY KEY,
    filename TEXT NOT NULL,
    status TEXT NOT NULL,
    total_rows INTEGER NOT NULL DEFAULT 0,
    success_rows INTEGER NOT NULL DEFAULT 0,
    failed_rows INTEGER NOT NULL DEFAULT 0,
    progress INTEGER NOT NULL DEFAULT 0,
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS import_job_errors (
    id BIGSERIAL PRIMARY KEY,
    import_job_id BIGINT NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
    row_number INTEGER NOT NULL,
    raw_content TEXT,
    error_message TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS aggregation_task_runs (
    id BIGSERIAL PRIMARY KEY,
    task_name TEXT NOT NULL,
    window_type TEXT NOT NULL,
    window_start TIMESTAMPTZ,
    window_end TIMESTAMPTZ,
    status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    processed_rows BIGINT NOT NULL DEFAULT 0,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    error_message TEXT
);

CREATE TABLE IF NOT EXISTS alert_histories (
    id BIGSERIAL PRIMARY KEY,
    alert_id BIGINT NOT NULL REFERENCES alerts(id) ON DELETE CASCADE,
    from_status TEXT,
    to_status TEXT NOT NULL,
    operator TEXT,
    comment TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS platform_settings (
    setting_key TEXT PRIMARY KEY,
    payload JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
