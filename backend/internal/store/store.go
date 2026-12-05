package store

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
	"traffic-platform/internal/model"
)

type Store struct {
	mu                      sync.RWMutex
	events                  []model.Event
	aggregates              map[string][]model.AggregatePoint
	aggregates1m            map[string][]model.AggregatePoint
	intersections           []model.Intersection
	alerts                  []model.Alert
	histories               []model.AlertHistory
	importJobs              []model.ImportJob
	runs                    []model.AggregationRun
	nextAlertID             int
	nextHistoryID           int
	nextJobID               int
	nextRunID               int
	demoLastBucket          time.Time
	statePath               string
	db                      *sql.DB
	storage                 string
	lastPersistAt           time.Time
	persistenceErr          string
	demoEnabled             bool
	requestCount            int64
	requestErrors           int64
	dashboardRequests       int64
	dashboardLatencyTotalMs float64
	eventRejected           int64
	lastRequestAt           time.Time
	externalSources         []model.ExternalSourceStatus
	activeMetricSource      string
	pgSyncedEvents          map[string]struct{}
	pgSyncedAgg1m           map[string]string
	pgSyncedAgg5m           map[string]string
}

type persistedState struct {
	Intersections  []model.Intersection   `json:"intersections,omitempty"`
	Version        int                    `json:"version"`
	Events         []model.Event          `json:"events"`
	Alerts         []model.Alert          `json:"alerts"`
	Histories      []model.AlertHistory   `json:"histories"`
	ImportJobs     []model.ImportJob      `json:"importJobs"`
	Runs           []model.AggregationRun `json:"runs"`
	NextAlertID    int                    `json:"nextAlertId"`
	NextHistoryID  int                    `json:"nextHistoryId"`
	NextJobID      int                    `json:"nextJobId"`
	NextRunID      int                    `json:"nextRunId"`
	DemoLastBucket time.Time              `json:"demoLastBucket"`
	DemoEnabled    *bool                  `json:"demoEnabled,omitempty"`
}

// New creates a store backed by an optional SQLite state file. Tests and
// local development use this entry point; the server uses Open so that a
// PostgreSQL connection failure is surfaced instead of silently falling back.
func New(statePath ...string) *Store {
	path := ""
	if len(statePath) > 0 {
		path = strings.TrimSpace(statePath[0])
	}
	s := baseStore(path)
	if path != "" && s.loadState() {
		s.refreshAggregatesLocked()
		s.ensureCountersLocked()
		return s
	}
	s.seed()
	s.persistLocked()
	return s
}

// Open creates a persistent store. When databaseURL is provided, all records
// are stored in PostgreSQL. Otherwise the optional SQLite state file is used.
// A configured database must be reachable and writable; it never silently
// falls back to another storage backend.
func Open(statePath, databaseURL string) (*Store, error) {
	databaseURL = strings.TrimSpace(databaseURL)
	if databaseURL != "" {
		s := baseStore("")
		s.storage = "PostgreSQL"
		db, err := sql.Open("postgres", databaseURL)
		if err != nil {
			return nil, fmt.Errorf("open postgres: %w", err)
		}
		db.SetMaxOpenConns(12)
		db.SetMaxIdleConns(4)
		db.SetConnMaxLifetime(30 * time.Minute)
		if err := db.Ping(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("connect postgres: %w", err)
		}
		s.db = db
		if err := s.ensurePostgresSchema(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("prepare postgres schema: %w", err)
		}
		if s.loadPostgres() {
			s.refreshAggregatesLocked()
			s.ensureCountersLocked()
			s.markInFlightImportsFailed()
			if err := s.persistLockedErr(); err != nil {
				_ = db.Close()
				return nil, fmt.Errorf("repair interrupted records: %w", err)
			}
			return s, nil
		}
		s.seed()
		if err := s.persistLockedErr(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("seed postgres: %w", err)
		}
		return s, nil
	}

	path := strings.TrimSpace(statePath)
	s := baseStore(path)
	if path != "" && s.loadState() {
		s.refreshAggregatesLocked()
		s.ensureCountersLocked()
		return s, nil
	}
	s.seed()
	s.persistLocked()
	if s.persistenceErr != "" {
		return nil, errors.New(s.persistenceErr)
	}
	return s, nil
}

func baseStore(path string) *Store {
	demoEnabled := !isFalse(os.Getenv("DEMO_DATA"))
	s := &Store{
		aggregates:         make(map[string][]model.AggregatePoint),
		aggregates1m:       make(map[string][]model.AggregatePoint),
		statePath:          path,
		storage:            "Memory",
		demoEnabled:        demoEnabled,
		activeMetricSource: strings.TrimSpace(os.Getenv("TRAFFIC_ACTIVE_SOURCE")),
		intersections: []model.Intersection{
			{ID: "A-101", Name: "滨江大道 · 江湾路", Zone: "滨江片区", Direction: "东向"},
			{ID: "A-204", Name: "中山路 · 建设街", Zone: "中心城区", Direction: "南向"},
			{ID: "B-118", Name: "机场路 · 云港路", Zone: "空港片区", Direction: "西向"},
			{ID: "C-305", Name: "科技路 · 创新大道", Zone: "科创园区", Direction: "北向"},
			{ID: "C-312", Name: "环城西路 · 金融街", Zone: "西城片区", Direction: "东向"},
			{ID: "D-402", Name: "人民路 · 解放路", Zone: "老城片区", Direction: "南向"},
			{ID: "D-417", Name: "东站路 · 站前街", Zone: "东站片区", Direction: "北向"},
			{ID: "E-509", Name: "滨海路 · 海星街", Zone: "滨海片区", Direction: "西向"},
			{ID: "E-516", Name: "南环路 · 远洋街", Zone: "南城片区", Direction: "东向"},
			{ID: "F-608", Name: "北环路 · 望湖街", Zone: "北城片区", Direction: "南向"},
		},
	}
	if path != "" {
		s.storage = "SQLite"
	}
	if s.activeMetricSource != "" {
		s.demoEnabled = false
		s.intersections = nil
	}
	return s
}

func (s *Store) loadState() bool {
	if s.db != nil {
		return s.loadPostgres()
	}
	if err := os.MkdirAll(filepath.Dir(s.statePath), 0o750); err != nil {
		s.persistenceErr = err.Error()
		return false
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(s.statePath))
	if err != nil {
		s.persistenceErr = err.Error()
		return false
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS platform_state (state_key TEXT PRIMARY KEY, payload BLOB NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		s.persistenceErr = err.Error()
		return false
	}
	var content []byte
	err = db.QueryRow(`SELECT payload FROM platform_state WHERE state_key = 'main'`).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		s.persistenceErr = err.Error()
		return false
	}
	var state persistedState
	if err := json.Unmarshal(content, &state); err != nil || state.Version != 1 {
		if err != nil {
			s.persistenceErr = "状态文件无法读取: " + err.Error()
		} else {
			s.persistenceErr = "状态文件版本不受支持"
		}
		return false
	}
	s.events = state.Events
	if state.Intersections != nil {
		s.intersections = state.Intersections
	}
	s.alerts = state.Alerts
	s.histories = state.Histories
	s.importJobs = state.ImportJobs
	s.runs = state.Runs
	s.nextAlertID = state.NextAlertID
	s.nextHistoryID = state.NextHistoryID
	s.nextJobID = state.NextJobID
	s.nextRunID = state.NextRunID
	s.demoLastBucket = state.DemoLastBucket
	if state.DemoEnabled != nil {
		s.demoEnabled = *state.DemoEnabled
	}
	if isFalse(os.Getenv("DEMO_DATA")) || s.activeMetricSource != "" {
		s.demoEnabled = false
	}
	s.markInFlightImportsFailed()
	s.persistLocked()
	return true
}

func (s *Store) markInFlightImportsFailed() {
	for index := range s.importJobs {
		if s.importJobs[index].Status == "running" || s.importJobs[index].Status == "pending" {
			s.importJobs[index].Status = "failed"
			s.importJobs[index].ErrorMessage = "服务在任务完成前重启，请重新上传文件"
			completed := time.Now().UTC()
			s.importJobs[index].CompletedAt = &completed
		}
	}
}

func (s *Store) ensureCountersLocked() {
	if s.nextAlertID < 1 {
		s.nextAlertID = 1
	}
	if s.nextHistoryID < 1 {
		s.nextHistoryID = 1
	}
	if s.nextJobID < 1 {
		s.nextJobID = 1
	}
	if s.nextRunID < 1 {
		s.nextRunID = 1
	}
	for _, item := range s.alerts {
		if item.ID >= s.nextAlertID {
			s.nextAlertID = item.ID + 1
		}
	}
	for _, item := range s.histories {
		if item.ID >= s.nextHistoryID {
			s.nextHistoryID = item.ID + 1
		}
	}
	for _, item := range s.importJobs {
		if item.ID >= s.nextJobID {
			s.nextJobID = item.ID + 1
		}
	}
	for _, item := range s.runs {
		if item.ID >= s.nextRunID {
			s.nextRunID = item.ID + 1
		}
	}
}

func (s *Store) persistLocked() {
	if s.db != nil {
		_ = s.persistLockedErr()
		return
	}
	if s.statePath == "" {
		return
	}
	state := persistedState{
		Intersections:  s.intersections,
		Version:        1,
		Events:         s.events,
		Alerts:         s.alerts,
		Histories:      s.histories,
		ImportJobs:     s.importJobs,
		Runs:           s.runs,
		NextAlertID:    s.nextAlertID,
		NextHistoryID:  s.nextHistoryID,
		NextJobID:      s.nextJobID,
		NextRunID:      s.nextRunID,
		DemoLastBucket: s.demoLastBucket,
		DemoEnabled:    &s.demoEnabled,
	}
	content, err := json.Marshal(state)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.statePath), 0o750)
	}
	var db *sql.DB
	if err == nil {
		db, err = sql.Open("sqlite", "file:"+filepath.ToSlash(s.statePath))
	}
	if db != nil {
		defer db.Close()
	}
	if err == nil {
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS platform_state (state_key TEXT PRIMARY KEY, payload BLOB NOT NULL, updated_at TEXT NOT NULL)`)
	}
	if err == nil {
		_, err = db.Exec(`INSERT INTO platform_state(state_key, payload, updated_at) VALUES('main', ?, ?) ON CONFLICT(state_key) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at`, content, time.Now().UTC().Format(time.RFC3339Nano))
	}
	if err != nil {
		s.persistenceErr = err.Error()
		return
	}
	s.persistenceErr = ""
	s.lastPersistAt = time.Now().UTC()
}

func (s *Store) persistLockedErr() error {
	if s.db == nil {
		return nil
	}
	if err := s.persistPostgres(); err != nil {
		s.persistenceErr = err.Error()
		return err
	}
	s.persistenceErr = ""
	s.lastPersistAt = time.Now().UTC()
	return nil
}

func (s *Store) seed() {
	now := time.Now().UTC()
	s.nextJobID = 1
	if !s.demoEnabled {
		s.demoLastBucket = now.Truncate(5 * time.Minute)
		return
	}
	base := now.Add(-7 * 24 * time.Hour).Truncate(5 * time.Minute)
	for i := 0; i < 7*288; i++ {
		pointTime := base.Add(time.Duration(i) * 5 * time.Minute)
		for index, intersection := range s.intersections {
			morning := math.Max(0, math.Sin(float64(i%288)/288*math.Pi*2-0.8))
			evening := math.Max(0, math.Sin(float64(i%288)/288*math.Pi*2-3.2))
			pulse := 1 + morning*0.65 + evening*0.85
			phase := math.Sin(float64(i)/11+float64(index)/2.4) * 0.14
			count := int(math.Round((30 + float64(index%4)*5) * pulse * (1 + phase)))
			speed := 36 - pulse*8 - float64(index%3)*1.9 - phase*6
			if count < 8 {
				count = 8
			}
			if speed < 11 {
				speed = 11
			}
			if index == 0 && i == 7*288-1 {
				count *= 3
			}
			if index == 1 && i >= 7*288-3 {
				speed = 11.2
			}
			s.events = append(s.events, model.Event{
				ID:             fmt.Sprintf("seed-%04d-%s", i, intersection.ID),
				IntersectionID: intersection.ID,
				EventTime:      pointTime,
				VehicleCount:   count,
				AvgSpeed:       round(speed, 1),
				Source:         "simulator",
			})
		}
	}
	s.refreshAggregatesLocked()
	// The last seeded point is one bucket behind the current clock. Allow the
	// first scheduler tick to fill that current bucket immediately.
	s.demoLastBucket = now.Truncate(5 * time.Minute).Add(-5 * time.Minute)
	s.seedAlerts(now)
	s.seedRuns(now)
}

// GenerateDemoEvents appends one fresh sample per intersection for the current
// five-minute bucket. The service uses this only for the built-in demo mode;
// imported and API-ingested events remain untouched.
func (s *Store) GenerateDemoEvents(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.demoEnabled {
		return 0
	}

	bucket := now.UTC().Truncate(5 * time.Minute)
	if !bucket.After(s.demoLastBucket) {
		return 0
	}

	local := bucket.In(time.Local)
	minuteOfDay := float64(local.Hour()*60 + local.Minute())
	cycle := minuteOfDay / (24 * 60) * math.Pi * 2
	morning := math.Max(0, math.Sin(cycle-0.8))
	evening := math.Max(0, math.Sin(cycle-3.2))
	pulse := 1 + morning*0.65 + evening*0.85
	bucketIndex := float64(bucket.Unix() / 300)

	for index, intersection := range s.intersections {
		phase := math.Sin(bucketIndex/11+float64(index)/2.4) * 0.14
		count := int(math.Round((30 + float64(index%4)*5) * pulse * (1 + phase)))
		speed := 36 - pulse*8 - float64(index%3)*1.9 - phase*6
		if count < 8 {
			count = 8
		}
		if speed < 11 {
			speed = 11
		}
		// Keep one visible slow-speed hotspot in the demo feed so the alert
		// workflow stays useful while the rest of the network moves normally.
		if index == 1 {
			speed = 11.2
		}
		s.events = append(s.events, model.Event{
			ID:             fmt.Sprintf("demo-%d-%s", bucket.Unix(), intersection.ID),
			IntersectionID: intersection.ID,
			EventTime:      bucket,
			VehicleCount:   count,
			AvgSpeed:       round(speed, 1),
			Source:         "simulator",
		})
	}
	s.demoLastBucket = bucket
	s.refreshAggregatesLocked()
	s.persistLocked()
	return len(s.intersections)
}

func (s *Store) HasIntersection(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, intersection := range s.intersections {
		if intersection.ID == id {
			return true
		}
	}
	return false
}

// Regions returns distinct non-empty zone names for active metric locations.
func (s *Store) Regions() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	regions := make(map[string]string)
	for _, intersection := range s.intersections {
		if !s.metricIntersectionLocked(intersection.ID) {
			continue
		}
		label := strings.TrimSpace(intersection.Zone)
		if label == "" {
			continue
		}
		key := strings.ToLower(label)
		if _, exists := regions[key]; !exists {
			regions[key] = label
		}
	}
	items := make([]string, 0, len(regions))
	for _, region := range regions {
		items = append(items, region)
	}
	sort.Strings(items)
	return items
}

func (s *Store) regionMatchesLocked(intersectionID, region string) bool {
	region = strings.TrimSpace(region)
	if region == "" {
		return true
	}
	for _, intersection := range s.intersections {
		if intersection.ID == intersectionID {
			return strings.EqualFold(strings.TrimSpace(intersection.Zone), region)
		}
	}
	return false
}

func (s *Store) DataStatus() model.DataStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sources := map[string]*model.DataSourceSummary{}
	for _, event := range s.events {
		if s.activeMetricSource != "" && event.Source != s.activeMetricSource {
			continue
		}
		name := event.Source
		if name == "" {
			name = "unknown"
		}
		if sources[name] == nil {
			sources[name] = &model.DataSourceSummary{Name: name}
		}
		item := sources[name]
		item.EventCount++
		if item.LatestEvent == "" || event.EventTime.After(parseTime(item.LatestEvent)) {
			item.LatestEvent = event.EventTime.UTC().Format(time.RFC3339)
		}
	}
	items := make([]model.DataSourceSummary, 0, len(sources))
	for _, item := range sources {
		items = append(items, *item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	externalSources := make([]model.ExternalSourceStatus, 0, len(s.externalSources))
	for _, provider := range s.externalSources {
		if s.activeMetricSource != "" && provider.Name != s.activeMetricSource && provider.Name != s.activeMetricSource+"-history" {
			continue
		}
		externalSources = append(externalSources, provider)
	}
	activeEvents := s.metricEventsLocked()
	status := model.DataStatus{Storage: s.storage, Persistent: s.statePath != "" || s.db != nil, Database: s.storage, PersistenceError: s.persistenceErr, DataSources: items, ExternalSources: externalSources, DemoEnabled: s.demoEnabled, TotalEvents: len(activeEvents), ImportTotal: len(s.importJobs), RequestCount: s.requestCount, RequestErrors: s.requestErrors, DashboardRequests: s.dashboardRequests, EventRejected: s.eventRejected}
	status.ActiveMetricSource = s.activeMetricSource
	if s.dashboardRequests > 0 {
		status.DashboardLatencyMs = round(s.dashboardLatencyTotalMs/float64(s.dashboardRequests), 1)
	}
	if !s.lastRequestAt.IsZero() {
		last := s.lastRequestAt
		status.LastRequestAt = &last
	}
	for _, alert := range s.alerts {
		if !s.metricIntersectionLocked(alert.IntersectionID) {
			continue
		}
		if alert.Status == "resolved" {
			status.ResolvedAlerts++
		} else {
			status.ActiveAlerts++
		}
	}
	for _, job := range s.importJobs {
		if job.Status == "succeeded" || job.Status == "partially_failed" {
			status.ImportSucceeded++
		}
	}
	status.AggregationRuns = len(s.runs)
	for _, run := range s.runs {
		if run.Status == "failed" {
			status.AggregationFailed++
		}
	}
	if !s.lastPersistAt.IsZero() {
		last := s.lastPersistAt
		status.LastPersisted = &last
	}
	return status
}

// SetExternalSources updates volatile upstream health information. Provider
// credentials and camera snapshots are intentionally kept outside the event
// persistence model; this status is rebuilt when the process starts.
func (s *Store) SetExternalSources(statuses []model.ExternalSourceStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.externalSources = append([]model.ExternalSourceStatus(nil), statuses...)
}

// RecordRequest contributes to the runtime metrics exposed by the admin
// status endpoint. Health checks are excluded so monitoring probes do not
// inflate the product's operational traffic.
func (s *Store) RecordRequest(path string, status int, elapsed time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requestCount++
	if status >= 400 {
		s.requestErrors++
	}
	if strings.HasPrefix(path, "/api/dashboard/") {
		s.dashboardRequests++
		s.dashboardLatencyTotalMs += float64(elapsed.Microseconds()) / 1000
	}
	s.lastRequestAt = time.Now().UTC()
}

func (s *Store) RecordRejectedEvent() {
	s.mu.Lock()
	s.eventRejected++
	s.mu.Unlock()
}

func parseTime(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339, value)
	return parsed
}

func isFalse(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "0", "false", "off", "no":
		return true
	default:
		return false
	}
}

func (s *Store) seedAlerts(now time.Time) {
	s.alerts = []model.Alert{
		{ID: 1, IntersectionID: "A-204", IntersectionName: "中山路 · 建设街", Level: "critical", RuleCode: "LOW_SPEED_PERSIST", Status: "new", Message: "连续 3 个 5 分钟窗口平均车速低于 15 km/h", TriggeredAt: now.Add(-15 * time.Minute)},
		{ID: 2, IntersectionID: "A-101", IntersectionName: "滨江大道 · 江湾路", Level: "warning", RuleCode: "FLOW_SPIKE", Status: "acknowledged", Message: "当前 5 分钟车流高于前 30 分钟均值 1.8 倍", TriggeredAt: now.Add(-5 * time.Minute)},
		{ID: 3, IntersectionID: "B-118", IntersectionName: "机场路 · 云港路", Level: "warning", RuleCode: "FLOW_SPIKE", Status: "resolved", Message: "当前车流高于近 5 分钟均值 1.5 倍", TriggeredAt: now.Add(-2 * time.Hour), ResolvedAt: ptr(now.Add(-90 * time.Minute))},
		{ID: 4, IntersectionID: "C-305", IntersectionName: "科技路 · 创新大道", Level: "info", RuleCode: "DATA_LAG", Status: "resolved", Message: "数据延迟超过 3 分钟，已恢复", TriggeredAt: now.Add(-4 * time.Hour), ResolvedAt: ptr(now.Add(-3*time.Hour - 45*time.Minute))},
	}
	s.nextAlertID = 5
	s.histories = []model.AlertHistory{
		{ID: 1, AlertID: 2, FromStatus: "new", ToStatus: "acknowledged", Operator: "值班员 / 林", Comment: "已通知路口巡检组", CreatedAt: now.Add(-24 * time.Minute)},
		{ID: 2, AlertID: 3, FromStatus: "acknowledged", ToStatus: "resolved", Operator: "值班员 / 陈", Comment: "车流已恢复至基线", CreatedAt: now.Add(-90 * time.Minute)},
		{ID: 3, AlertID: 4, FromStatus: "new", ToStatus: "resolved", Operator: "系统", Comment: "数据源恢复", CreatedAt: now.Add(-3*time.Hour - 45*time.Minute)},
	}
	s.nextHistoryID = 4
}

func (s *Store) seedRuns(now time.Time) {
	for i := 0; i < 6; i++ {
		end := now.Add(-time.Duration(i) * 5 * time.Minute)
		start := end.Add(-time.Duration(2+i%3) * time.Second)
		s.runs = append(s.runs, model.AggregationRun{
			ID:            i + 1,
			TaskName:      "traffic_window_aggregation",
			WindowType:    []string{"5m", "1m"}[i%2],
			WindowStart:   end.Add(-5 * time.Minute),
			WindowEnd:     end,
			Status:        "succeeded",
			ProcessedRows: 480 + i*18,
			StartedAt:     ptr(start),
			CompletedAt:   ptr(end),
			DurationMs:    int64(900 + i*127),
		})
	}
	s.nextRunID = 7
}

func (s *Store) refreshAggregatesLocked() {
	events := s.metricEventsLocked()
	s.aggregates1m = buildAggregates(events, time.Minute)
	s.aggregates = buildAggregates(events, 5*time.Minute)
}

func buildAggregates(events []model.Event, windowSize time.Duration) map[string][]model.AggregatePoint {
	aggregates := make(map[string][]model.AggregatePoint)
	type bucket struct {
		vehicles int
		speedSum float64
	}
	buckets := make(map[string]map[time.Time]*bucket)
	for _, event := range events {
		// A native hourly observation cannot be assigned to a one/five-minute
		// bucket. Native summaries and trends handle it at its own resolution.
		if time.Duration(event.WindowSeconds)*time.Second > windowSize {
			continue
		}
		window := event.EventTime.UTC().Truncate(windowSize)
		if buckets[event.IntersectionID] == nil {
			buckets[event.IntersectionID] = make(map[time.Time]*bucket)
		}
		if buckets[event.IntersectionID][window] == nil {
			buckets[event.IntersectionID][window] = &bucket{}
		}
		b := buckets[event.IntersectionID][window]
		b.vehicles += event.VehicleCount
		b.speedSum += event.AvgSpeed * float64(event.VehicleCount)
	}
	for intersectionID, byWindow := range buckets {
		points := make([]model.AggregatePoint, 0, len(byWindow))
		for window, b := range byWindow {
			avgSpeed := 0.0
			if b.vehicles > 0 {
				avgSpeed = b.speedSum / float64(b.vehicles)
			}
			points = append(points, model.AggregatePoint{WindowStart: window, TotalVehicles: b.vehicles, AvgSpeed: round(avgSpeed, 1), CongestionIndex: congestionIndexObserved(avgSpeed, b.vehicles > 0)})
		}
		sort.Slice(points, func(i, j int) bool { return points[i].WindowStart.Before(points[j].WindowStart) })
		aggregates[intersectionID] = points
	}
	return aggregates
}

func (s *Store) Overview() model.Overview {
	return s.OverviewFiltered("")
}

// OverviewFiltered returns the overview for one Intersection.Zone. Matching
// is case-insensitive and whitespace around the requested region is ignored.
// An empty region preserves the original all-regions overview.
func (s *Store) OverviewFiltered(region string) model.Overview {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now().UTC()
	latest := s.latestSummariesForRegionLocked(region)
	windowSeconds := 0
	mixedWindows := false
	for i, summary := range latest {
		if i == 0 {
			windowSeconds = summary.WindowSeconds
		} else if summary.WindowSeconds != windowSeconds {
			mixedWindows = true
		}
	}
	if mixedWindows {
		windowSeconds = 3600
	}
	var total int
	var countSum, speedSum, speedWeight, congestionSum float64
	for _, summary := range latest {
		weight := float64(summary.TotalVehicles)
		if mixedWindows && summary.WindowSeconds > 0 {
			weight *= 3600 / float64(summary.WindowSeconds)
		}
		countSum += weight
		speedSum += summary.AvgSpeed * weight
		speedWeight += weight
		congestionSum += summary.CongestionIndex
	}
	total = int(math.Round(countSum))
	avgSpeed := 0.0
	congestion := 0.0
	if len(latest) > 0 {
		if speedWeight > 0 {
			avgSpeed = speedSum / speedWeight
		}
		congestion = congestionSum / float64(len(latest))
	}
	active := 0
	for _, alert := range s.alerts {
		if !s.metricIntersectionLocked(alert.IntersectionID) {
			continue
		}
		if !s.regionMatchesLocked(alert.IntersectionID, region) {
			continue
		}
		if alert.Status != "resolved" {
			active++
		}
	}
	hotspot := model.IntersectionSummary{}
	if len(latest) > 0 {
		hotspot = latest[0]
	}
	latestEvent := time.Time{}
	for _, event := range s.metricEventsLocked() {
		if !s.regionMatchesLocked(event.IntersectionID, region) {
			continue
		}
		if event.EventTime.After(latestEvent) {
			latestEvent = event.EventTime
		}
	}
	freshness := "暂无事件数据"
	if !latestEvent.IsZero() {
		age := now.Sub(latestEvent)
		switch {
		case age < time.Minute:
			freshness = "刚刚"
		case age < time.Hour:
			freshness = fmt.Sprintf("%d 分钟前", int(age.Minutes()))
		default:
			freshness = fmt.Sprintf("%d 小时前", int(age.Hours()))
		}
	}
	return model.Overview{WindowSeconds: windowSeconds, CountNormalized: mixedWindows, TotalVehicles: total, ActiveAlerts: active, AvgSpeed: round(avgSpeed, 1), CongestionIndex: round(congestion, 1), Hotspot: hotspot, UpdatedAt: now, DataFreshness: freshness}
}

func (s *Store) Trend(rangeName, metric string) model.TrendResponse {
	return s.TrendFiltered(model.TrendQuery{Range: rangeName, Metric: metric})
}

func (s *Store) TrendFiltered(query model.TrendQuery) model.TrendResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rangeName := query.Range
	metric := query.Metric
	if rangeName == "" {
		rangeName = "24h"
	}
	if metric == "" {
		metric = "vehicles"
	}
	now := time.Now().UTC()
	window := 24 * time.Hour
	step := time.Hour
	if query.StartTime != nil || query.EndTime != nil {
		rangeName = "custom"
		if query.EndTime != nil {
			now = query.EndTime.UTC()
		}
		if query.StartTime != nil {
			window = now.Sub(query.StartTime.UTC())
		}
		if window <= 0 {
			window = time.Hour
		}
	} else {
		switch rangeName {
		case "6h":
			window = 6 * time.Hour
			step = 30 * time.Minute
		case "7d":
			window = 7 * 24 * time.Hour
			step = 6 * time.Hour
		}
	}
	intervalSteps := map[string]time.Duration{"1m": time.Minute, "5m": 5 * time.Minute, "15m": 15 * time.Minute, "30m": 30 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour}
	if selected, ok := intervalSteps[strings.TrimSpace(query.Interval)]; ok {
		step = selected
	} else if query.StartTime != nil || query.EndTime != nil {
		switch {
		case window <= 2*time.Hour:
			step = 5 * time.Minute
		case window <= 12*time.Hour:
			step = 30 * time.Minute
		case window <= 72*time.Hour:
			step = time.Hour
		default:
			step = 6 * time.Hour
		}
	}
	events := s.metricEventsLocked()
	// Do not display a completed hour as a five-minute or half-hour spike.
	// Increase the requested bucket to the coarsest selected observation.
	requestedStart := now.Add(-window)
	nativeStep := time.Duration(0)
	if query.StartTime != nil {
		requestedStart = query.StartTime.UTC()
	}
	for _, event := range events {
		if query.IntersectionID != "" && event.IntersectionID != query.IntersectionID {
			continue
		}
		eventEnd := event.EventTime.Add(time.Duration(event.WindowSeconds) * time.Second)
		if !s.regionMatchesLocked(event.IntersectionID, query.Region) || (event.EventTime.Before(requestedStart) && !eventEnd.After(requestedStart)) || !event.EventTime.Before(now) {
			continue
		}
		if native := time.Duration(event.WindowSeconds) * time.Second; native > step {
			step = native
		}
		if native := time.Duration(event.WindowSeconds) * time.Second; native > nativeStep {
			nativeStep = native
		}
	}
	// Trends compare completed windows only. Explicit ranges keep their end as
	// an exclusive boundary; preset ranges end at the latest completed bucket.
	end := now.Truncate(step)
	if query.EndTime != nil {
		end = query.EndTime.UTC()
	}
	start := end.Add(-window)
	if query.StartTime != nil {
		start = query.StartTime.UTC()
	}
	if nativeStep >= time.Hour {
		// A custom range may cut through an official hour. Return complete
		// source windows rather than relocating that hour to a shifted bucket.
		if truncated := start.Truncate(nativeStep); !truncated.Equal(start) {
			start = truncated.Add(nativeStep)
		}
		end = end.Truncate(nativeStep)
	}
	points := make([]model.TrendPoint, 0)
	for pointTime := start; pointTime.Before(end); pointTime = pointTime.Add(step) {
		var vehicles int
		hasData := false
		var speedWeighted, speedWeight float64
		for _, event := range events {
			if query.IntersectionID != "" && event.IntersectionID != query.IntersectionID {
				continue
			}
			if !s.regionMatchesLocked(event.IntersectionID, query.Region) {
				continue
			}
			if !event.EventTime.Before(pointTime) && event.EventTime.Before(pointTime.Add(step)) && !event.EventTime.After(end) {
				if event.WindowSeconds > 0 && event.EventTime.Add(time.Duration(event.WindowSeconds)*time.Second).After(end) {
					continue
				}
				hasData = true
				vehicles += event.VehicleCount
				speedWeighted += event.AvgSpeed * float64(event.VehicleCount)
				speedWeight += float64(event.VehicleCount)
			}
		}
		avgSpeed := 0.0
		if speedWeight > 0 {
			avgSpeed = speedWeighted / speedWeight
		}
		labelFormat := "15:04"
		if step >= 24*time.Hour {
			labelFormat = "01-02"
		} else if step >= 6*time.Hour {
			labelFormat = "01-02 15:04"
		}
		points = append(points, model.TrendPoint{HasData: hasData, Label: pointTime.In(time.Local).Format(labelFormat), Timestamp: pointTime.Format(time.RFC3339), TotalVehicles: vehicles, AvgSpeed: round(avgSpeed, 1), CongestionIndex: congestionIndexObserved(avgSpeed, vehicles > 0)})
	}
	delta := 0.0
	measured := make([]model.TrendPoint, 0, len(points))
	for _, point := range points {
		if point.HasData {
			measured = append(measured, point)
		}
	}
	if len(measured) > 1 {
		first := trendValue(measured[0], metric)
		last := trendValue(measured[len(measured)-1], metric)
		if first != 0 {
			delta = (last - first) / math.Abs(first) * 100
		}
	}
	unit := map[string]string{"vehicles": "辆 / 窗口", "speed": "km/h", "congestion": "指数"}[metric]
	if unit == "" {
		unit = "辆 / 窗口"
	}
	if metric == "vehicles" {
		if step == time.Hour {
			unit = "辆 / 小时"
		} else {
			unit = fmt.Sprintf("辆 / %d 分钟", int(step/time.Minute))
		}
	}
	return model.TrendResponse{IntervalSeconds: int(step / time.Second), Metric: metric, Range: rangeName, Points: points, Delta: round(delta, 1), Unit: unit, UpdatedAt: now}
}

func (s *Store) TopIntersections(limit int) []model.IntersectionSummary {
	return s.TopIntersectionsFiltered(limit, nil, nil)
}

func (s *Store) TopIntersectionsFiltered(limit int, startTime, endTime *time.Time, regions ...string) []model.IntersectionSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	region := ""
	if len(regions) > 0 {
		region = regions[0]
	}
	items := s.latestSummariesForRegionLocked(region)
	if startTime != nil || endTime != nil {
		items = s.rangeSummariesForRegionLocked(startTime, endTime, region)
	}
	if limit <= 0 || limit > len(items) {
		limit = len(items)
	}
	return items[:limit]
}

func (s *Store) rangeSummariesLocked(startTime, endTime *time.Time) []model.IntersectionSummary {
	return s.rangeSummariesForRegionLocked(startTime, endTime, "")
}

func (s *Store) rangeSummariesForRegionLocked(startTime, endTime *time.Time, region string) []model.IntersectionSummary {
	items := make([]model.IntersectionSummary, 0, len(s.intersections))
	for _, intersection := range s.intersections {
		if !s.metricIntersectionLocked(intersection.ID) {
			continue
		}
		if !s.regionMatchesLocked(intersection.ID, region) {
			continue
		}
		vehicles := 0
		speedWeighted, speedWeight := 0.0, 0.0
		for _, event := range s.metricEventsLocked() {
			if s.activeMetricSource != "" && event.Source != s.activeMetricSource {
				continue
			}
			if event.IntersectionID != intersection.ID {
				continue
			}
			if startTime != nil && event.EventTime.Before(*startTime) {
				continue
			}
			if endTime != nil && event.EventTime.After(*endTime) {
				continue
			}
			vehicles += event.VehicleCount
			speedWeighted += event.AvgSpeed * float64(event.VehicleCount)
			speedWeight += float64(event.VehicleCount)
		}
		if vehicles == 0 {
			continue
		}
		avgSpeed := 0.0
		if speedWeight > 0 {
			avgSpeed = speedWeighted / speedWeight
		}
		index := congestionIndexObserved(avgSpeed, vehicles > 0)
		status := "stable"
		if index >= 65 {
			status = "critical"
		} else if index >= 48 {
			status = "watch"
		}
		updated := time.Now().UTC()
		if endTime != nil {
			updated = endTime.UTC()
		} else if startTime != nil {
			updated = startTime.UTC()
		}
		items = append(items, model.IntersectionSummary{IntersectionID: intersection.ID, Name: intersection.Name, Zone: intersection.Zone, TotalVehicles: vehicles, AvgSpeed: round(avgSpeed, 1), CongestionIndex: index, Status: status, UpdatedAt: updated.Format(time.RFC3339)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CongestionIndex > items[j].CongestionIndex })
	for i := range items {
		items[i].Rank = i + 1
	}
	return items
}

func (s *Store) latestSummariesLocked() []model.IntersectionSummary {
	return s.latestSummariesForRegionLocked("")
}

func (s *Store) latestSummariesForRegionLocked(region string) []model.IntersectionSummary {
	items := make([]model.IntersectionSummary, 0, len(s.intersections))
	native := make(map[string]model.Event)
	for _, event := range s.metricEventsLocked() {
		if event.WindowSeconds <= 0 {
			continue
		}
		current, ok := native[event.IntersectionID]
		if !ok || event.EventTime.After(current.EventTime) || (event.EventTime.Equal(current.EventTime) && event.MeasurementKind == "raw") {
			native[event.IntersectionID] = event
		}
	}
	for _, intersection := range s.intersections {
		if !s.metricIntersectionLocked(intersection.ID) {
			continue
		}
		if !s.regionMatchesLocked(intersection.ID, region) {
			continue
		}
		points := s.aggregates[intersection.ID]
		event, hasNative := native[intersection.ID]
		if len(points) == 0 && !hasNative {
			continue
		}
		point := model.AggregatePoint{}
		windowSeconds := 0
		if hasNative {
			point = model.AggregatePoint{WindowStart: event.EventTime, TotalVehicles: event.VehicleCount, AvgSpeed: round(event.AvgSpeed, 1), CongestionIndex: congestionIndexObserved(event.AvgSpeed, event.VehicleCount > 0)}
			windowSeconds = event.WindowSeconds
		} else {
			point = points[len(points)-1]
		}
		status := "stable"
		if point.CongestionIndex >= 65 {
			status = "critical"
		} else if point.CongestionIndex >= 48 {
			status = "watch"
		}
		items = append(items, model.IntersectionSummary{WindowSeconds: windowSeconds, IntersectionID: intersection.ID, Name: intersection.Name, Zone: intersection.Zone, TotalVehicles: point.TotalVehicles, AvgSpeed: point.AvgSpeed, CongestionIndex: point.CongestionIndex, Status: status, UpdatedAt: point.WindowStart.Format(time.RFC3339)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CongestionIndex > items[j].CongestionIndex })
	for i := range items {
		items[i].Rank = i + 1
	}
	return items
}

func (s *Store) ListAlerts(level, status string) []model.Alert {
	return s.ListAlertsFiltered(level, status, nil, nil)
}

func (s *Store) ListAlertsFiltered(level, status string, startTime, endTime *time.Time, regions ...string) []model.Alert {
	s.mu.RLock()
	defer s.mu.RUnlock()
	region := ""
	if len(regions) > 0 {
		region = regions[0]
	}
	items := make([]model.Alert, 0, len(s.alerts))
	for _, alert := range s.alerts {
		if !s.metricIntersectionLocked(alert.IntersectionID) {
			continue
		}
		if !s.regionMatchesLocked(alert.IntersectionID, region) {
			continue
		}
		if level != "" && level != "all" && alert.Level != level {
			continue
		}
		if status != "" && status != "all" && alert.Status != status {
			continue
		}
		if startTime != nil && alert.TriggeredAt.Before(*startTime) {
			continue
		}
		if endTime != nil && alert.TriggeredAt.After(*endTime) {
			continue
		}
		items = append(items, alert)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].TriggeredAt.After(items[j].TriggeredAt) })
	return items
}

func (s *Store) UpdateAlert(id int, targetStatus string) (model.Alert, error) {
	return s.UpdateAlertAction(id, targetStatus, model.AlertAction{})
}

func (s *Store) UpdateAlertAction(id int, targetStatus string, action model.AlertAction) (model.Alert, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.alerts {
		if s.alerts[index].ID != id {
			continue
		}
		from := s.alerts[index].Status
		if targetStatus == "acknowledged" && from != "new" {
			return model.Alert{}, errors.New("只有新建告警可以确认")
		}
		if targetStatus == "resolved" && from == "resolved" {
			return model.Alert{}, errors.New("告警已经处理")
		}
		s.alerts[index].Status = targetStatus
		if targetStatus == "resolved" {
			now := time.Now().UTC()
			s.alerts[index].ResolvedAt = &now
		}
		operator := strings.TrimSpace(action.Operator)
		if operator == "" {
			operator = "当前值班员"
		}
		comment := strings.TrimSpace(action.Comment)
		if comment == "" {
			comment = statusComment(targetStatus)
		}
		s.histories = append(s.histories, model.AlertHistory{ID: s.nextHistoryID, AlertID: id, FromStatus: from, ToStatus: targetStatus, Operator: operator, Comment: comment, CreatedAt: time.Now().UTC()})
		s.nextHistoryID++
		s.persistLocked()
		return s.alerts[index], nil
	}
	return model.Alert{}, errors.New("告警不存在")
}

func (s *Store) StartImport(filename string) model.ImportJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	job := model.ImportJob{ID: s.nextJobID, Filename: filename, Status: "running", CreatedAt: time.Now().UTC()}
	s.nextJobID++
	started := time.Now().UTC()
	job.StartedAt = &started
	s.importJobs = append([]model.ImportJob{job}, s.importJobs...)
	s.persistLocked()
	return job
}

func (s *Store) ImportCSV(jobID int, reader io.Reader) model.ImportJob {
	s.mu.RLock()
	job := model.ImportJob{}
	for _, item := range s.importJobs {
		if item.ID == jobID {
			job = item
			break
		}
	}
	s.mu.RUnlock()
	if job.ID == 0 {
		return model.ImportJob{}
	}
	job.Status = "running"
	s.mu.Lock()
	s.updateImportJobLocked(job)
	s.mu.Unlock()

	csvReader := csv.NewReader(reader)
	csvReader.TrimLeadingSpace = true
	csvReader.FieldsPerRecord = -1
	inputSize := importReaderSize(reader)
	header, headerErr := csvReader.Read()
	if errors.Is(headerErr, io.EOF) {
		job.ErrorMessage = "CSV 文件为空"
		job.Errors = []model.ImportError{{RowNumber: 0, Message: "CSV 文件为空，必须包含表头和数据行"}}
		return s.finishImport(job)
	}
	if headerErr != nil {
		job.ErrorMessage = "CSV 表头读取失败"
		job.Errors = []model.ImportError{{RowNumber: importErrorLine(headerErr), Message: "CSV 表头读取失败: " + headerErr.Error()}}
		return s.finishImport(job)
	}
	required := []string{"intersection_id", "event_time", "vehicle_count", "avg_speed"}
	if len(header) < len(required) {
		job.ErrorMessage = "CSV 表头不完整"
		job.Errors = []model.ImportError{{RowNumber: 1, RawContent: strings.Join(header, ","), Message: "CSV 必须包含 intersection_id、event_time、vehicle_count、avg_speed 表头"}}
		return s.finishImport(job)
	}
	for index, field := range required {
		if !strings.EqualFold(strings.TrimSpace(header[index]), field) {
			job.ErrorMessage = "CSV 表头不正确"
			job.Errors = []model.ImportError{{RowNumber: 1, RawContent: strings.Join(header, ","), Message: fmt.Sprintf("第 %d 列应为 %s", index+1, field)}}
			return s.finishImport(job)
		}
	}

	const importBatchSize = 500
	batch := make([]model.Event, 0, importBatchSize)
	recordsSinceWrite := 0
	flushBatch := func() {
		if len(batch) == 0 && recordsSinceWrite == 0 {
			return
		}
		s.mu.Lock()
		if len(batch) > 0 {
			s.events = append(s.events, batch...)
		}
		job.Progress = importPercent(inputSize, csvReader.InputOffset())
		s.updateImportJobLocked(job)
		s.mu.Unlock()
		batch = make([]model.Event, 0, importBatchSize)
		recordsSinceWrite = 0
	}

	for {
		row, readErr := csvReader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		job.TotalRows++
		recordsSinceWrite++
		rowNumber := importErrorLine(readErr)
		if rowNumber <= 0 {
			if line, _ := csvReader.FieldPos(0); line > 0 {
				rowNumber = line
			}
		}
		if rowNumber <= 0 {
			rowNumber = job.TotalRows + 1
		}
		if readErr != nil {
			job.FailedRows++
			job.Errors = append(job.Errors, model.ImportError{RowNumber: rowNumber, RawContent: strings.Join(row, ","), Message: "CSV 行解析失败: " + readErr.Error()})
		} else if event, message := s.parseImportRecord(job.ID, rowNumber, row); message == "" {
			batch = append(batch, event)
			job.SuccessRows++
		} else {
			job.FailedRows++
			job.Errors = append(job.Errors, model.ImportError{RowNumber: rowNumber, RawContent: strings.Join(row, ","), Message: message})
		}
		job.Progress = importPercent(inputSize, csvReader.InputOffset())
		if len(batch) >= importBatchSize || recordsSinceWrite >= importBatchSize {
			flushBatch()
		}
	}
	if job.FailedRows == 0 {
		job.Status = "succeeded"
	} else if job.SuccessRows > 0 {
		job.Status = "partially_failed"
	} else {
		job.Status = "failed"
	}
	job.Progress = 100
	completed := time.Now().UTC()
	job.CompletedAt = &completed
	s.mu.Lock()
	if len(batch) > 0 {
		s.events = append(s.events, batch...)
	}
	s.refreshAggregatesLocked()
	s.updateImportJobLocked(job)
	s.mu.Unlock()
	return job
}

func (s *Store) parseImportRecord(jobID, rowNumber int, row []string) (model.Event, string) {
	if len(row) < 4 {
		return model.Event{}, "字段数量不足，至少需要 intersection_id、event_time、vehicle_count、avg_speed"
	}
	intersectionID := strings.TrimSpace(row[0])
	if intersectionID == "" {
		return model.Event{}, "intersection_id 不能为空"
	}
	if !s.HasIntersection(intersectionID) {
		return model.Event{}, "intersection_id 不存在于监测路口"
	}
	eventTime, err := time.Parse(time.RFC3339, strings.TrimSpace(row[1]))
	if err != nil {
		return model.Event{}, "event_time 必须是 RFC3339 时间"
	}
	if eventTime.After(time.Now().UTC().Add(5 * time.Minute)) {
		return model.Event{}, "event_time 不能晚于当前时间 5 分钟"
	}
	vehicles, err := strconv.Atoi(strings.TrimSpace(row[2]))
	if err != nil || vehicles < 0 {
		return model.Event{}, "vehicle_count 必须是非负整数"
	}
	speed, err := strconv.ParseFloat(strings.TrimSpace(row[3]), 64)
	if err != nil || speed < 0 {
		return model.Event{}, "avg_speed 必须是非负数字"
	}
	source := "csv"
	if len(row) >= 5 && strings.TrimSpace(row[4]) != "" {
		source = strings.TrimSpace(row[4])
	}
	return model.Event{ID: fmt.Sprintf("csv-%d-%d", jobID, rowNumber), IntersectionID: intersectionID, EventTime: eventTime, VehicleCount: vehicles, AvgSpeed: speed, Source: source}, ""
}

func importReaderSize(reader io.Reader) int64 {
	if file, ok := reader.(*os.File); ok {
		if info, err := file.Stat(); err == nil && info.Size() > 0 {
			return info.Size()
		}
	}
	seeker, ok := reader.(io.Seeker)
	if !ok {
		return 0
	}
	current, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0
	}
	end, err := seeker.Seek(0, io.SeekEnd)
	if err != nil {
		return 0
	}
	_, _ = seeker.Seek(current, io.SeekStart)
	return end
}

func importPercent(size, offset int64) int {
	if size <= 0 {
		return 0
	}
	percent := int(offset * 100 / size)
	if percent < 0 {
		return 0
	}
	if percent > 99 {
		return 99
	}
	return percent
}

func importErrorLine(err error) int {
	var parseErr *csv.ParseError
	if errors.As(err, &parseErr) {
		if parseErr.StartLine > 0 {
			return parseErr.StartLine
		}
		return parseErr.Line
	}
	return 0
}

func (s *Store) finishImport(job model.ImportJob) model.ImportJob {
	if job.ErrorMessage != "" {
		job.Status = "failed"
	} else if job.FailedRows == 0 {
		job.Status = "succeeded"
	} else if job.SuccessRows > 0 {
		job.Status = "partially_failed"
	} else {
		job.Status = "failed"
	}
	job.Progress = 100
	completed := time.Now().UTC()
	job.CompletedAt = &completed
	s.mu.Lock()
	s.updateImportJobLocked(job)
	s.mu.Unlock()
	return job
}

func (s *Store) updateImportProgress(job model.ImportJob) {
	s.mu.Lock()
	s.updateImportJobLocked(job)
	s.mu.Unlock()
}

func (s *Store) updateImportJobLocked(job model.ImportJob) {
	for index := range s.importJobs {
		if s.importJobs[index].ID == job.ID {
			s.importJobs[index] = job
			s.persistLocked()
			return
		}
	}
}

func (s *Store) ImportJobs() []model.ImportJob {
	return s.ImportJobsFiltered("", nil, nil)
}

func (s *Store) ImportJobsFiltered(status string, startTime, endTime *time.Time) []model.ImportJob {
	s.mu.RLock()
	defer s.mu.RUnlock()
	jobs := make([]model.ImportJob, 0, len(s.importJobs))
	for _, job := range s.importJobs {
		if status != "" && status != "all" && job.Status != status {
			continue
		}
		if startTime != nil && job.CreatedAt.Before(*startTime) {
			continue
		}
		if endTime != nil && job.CreatedAt.After(*endTime) {
			continue
		}
		jobs = append(jobs, job)
	}
	return jobs
}

func (s *Store) ImportJob(id int) (model.ImportJob, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, job := range s.importJobs {
		if job.ID == id {
			return job, true
		}
	}
	return model.ImportJob{}, false
}

func (s *Store) ImportErrors(id int) ([]model.ImportError, bool) {
	job, ok := s.ImportJob(id)
	if !ok {
		return nil, false
	}
	items := make([]model.ImportError, len(job.Errors))
	copy(items, job.Errors)
	return items, true
}

func (s *Store) FailImport(id int, message string) (model.ImportJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.importJobs {
		if s.importJobs[index].ID != id {
			continue
		}
		now := time.Now().UTC()
		s.importJobs[index].Status = "failed"
		s.importJobs[index].Progress = 100
		s.importJobs[index].ErrorMessage = message
		s.importJobs[index].CompletedAt = &now
		s.persistLocked()
		return s.importJobs[index], true
	}
	return model.ImportJob{}, false
}

func (s *Store) Runs() []model.AggregationRun {
	return s.RunsFiltered("", "", nil, nil)
}

func (s *Store) RunsFiltered(taskName, status string, startTime, endTime *time.Time) []model.AggregationRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	runs := make([]model.AggregationRun, 0, len(s.runs))
	for _, run := range s.runs {
		if taskName != "" && run.TaskName != taskName {
			continue
		}
		if status != "" && status != "all" && run.Status != status {
			continue
		}
		at := run.WindowEnd
		if run.StartedAt != nil {
			at = *run.StartedAt
		}
		if startTime != nil && at.Before(*startTime) {
			continue
		}
		if endTime != nil && at.After(*endTime) {
			continue
		}
		runs = append(runs, run)
	}
	return runs
}

func (s *Store) Histories() []model.AlertHistory {
	return s.HistoriesFiltered(nil, nil)
}

func (s *Store) HistoriesFiltered(startTime, endTime *time.Time) []model.AlertHistory {
	s.mu.RLock()
	defer s.mu.RUnlock()
	histories := make([]model.AlertHistory, 0, len(s.histories))
	for _, history := range s.histories {
		if s.activeMetricSource != "" {
			visible := false
			for _, alert := range s.alerts {
				if alert.ID == history.AlertID && s.metricIntersectionLocked(alert.IntersectionID) {
					visible = true
					break
				}
			}
			if !visible {
				continue
			}
		}
		if startTime != nil && history.CreatedAt.Before(*startTime) {
			continue
		}
		if endTime != nil && history.CreatedAt.After(*endTime) {
			continue
		}
		histories = append(histories, history)
	}
	return histories
}

func (s *Store) RunAggregation() model.AggregationRun {
	started := time.Now().UTC()
	s.mu.Lock()
	s.ensureCountersLocked()
	s.refreshAggregatesLocked()
	s.detectAlertsLocked(time.Now().UTC())
	processed := len(s.metricEventsLocked())
	completed := time.Now().UTC()
	var latestRun model.AggregationRun
	for _, windowType := range []string{"1m", "5m"} {
		windowDuration := time.Minute
		if windowType == "5m" {
			windowDuration = 5 * time.Minute
		}
		run := model.AggregationRun{ID: s.nextRunID, TaskName: "traffic_window_aggregation", WindowType: windowType, WindowStart: completed.Add(-windowDuration), WindowEnd: completed, Status: "succeeded", ProcessedRows: processed, StartedAt: &started, CompletedAt: &completed, DurationMs: completed.Sub(started).Milliseconds()}
		s.nextRunID++
		s.runs = append([]model.AggregationRun{run}, s.runs...)
		if windowType == "5m" {
			latestRun = run
		}
	}
	s.persistLocked()
	s.mu.Unlock()
	return latestRun
}

func (s *Store) detectAlertsLocked(now time.Time) {
	nativeWindows := make(map[string]model.Event)
	for _, event := range s.metricEventsLocked() {
		current, ok := nativeWindows[event.IntersectionID]
		if !ok || event.EventTime.After(current.EventTime) {
			nativeWindows[event.IntersectionID] = event
		}
	}
	for _, intersection := range s.intersections {
		if !s.metricIntersectionLocked(intersection.ID) {
			continue
		}
		if nativeWindows[intersection.ID].WindowSeconds > 300 {
			continue
		}
		points := s.aggregates[intersection.ID]
		if len(points) == 0 {
			continue
		}
		if len(points) >= 7 {
			current := points[len(points)-1]
			var baseline float64
			for _, point := range points[len(points)-7 : len(points)-1] {
				baseline += float64(point.TotalVehicles)
			}
			baseline /= 6
			if baseline > 0 && float64(current.TotalVehicles) > baseline*1.8 && !s.hasOpenAlert(intersection.ID, "FLOW_SPIKE") {
				s.alerts = append(s.alerts, model.Alert{ID: s.nextAlertID, IntersectionID: intersection.ID, IntersectionName: intersection.Name, Level: "warning", RuleCode: "FLOW_SPIKE", Status: "new", Message: "当前 5 分钟车流高于前 30 分钟均值 1.8 倍", TriggeredAt: current.WindowStart})
				s.nextAlertID++
			}
		}
		if len(points) >= 3 {
			recent := points[len(points)-3:]
			if recent[0].AvgSpeed < 15 && recent[1].AvgSpeed < 15 && recent[2].AvgSpeed < 15 && !s.hasOpenAlert(intersection.ID, "LOW_SPEED_PERSIST") {
				s.alerts = append(s.alerts, model.Alert{ID: s.nextAlertID, IntersectionID: intersection.ID, IntersectionName: intersection.Name, Level: "critical", RuleCode: "LOW_SPEED_PERSIST", Status: "new", Message: "连续 3 个 5 分钟窗口平均车速低于 15 km/h", TriggeredAt: now})
				s.nextAlertID++
			}
		}
	}
}

func (s *Store) hasOpenAlert(intersectionID, ruleCode string) bool {
	for _, alert := range s.alerts {
		if alert.IntersectionID == intersectionID && alert.RuleCode == ruleCode && alert.Status != "resolved" {
			return true
		}
	}
	return false
}

func (s *Store) AddEvent(event model.Event) (model.Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if event.Source == "" {
		event.Source = "api"
	}
	if event.ID != "" {
		for _, existing := range s.events {
			if existing.Source == event.Source && existing.ID == event.ID {
				return existing, false
			}
		}
	}
	if event.ID == "" {
		event.ID = fmt.Sprintf("event-%d", len(s.events)+1)
	}
	s.events = append(s.events, event)
	s.refreshAggregatesLocked()
	s.persistLocked()
	return event, true
}

func trendValue(point model.TrendPoint, metric string) float64 {
	switch metric {
	case "speed":
		return point.AvgSpeed
	case "congestion":
		return point.CongestionIndex
	default:
		return float64(point.TotalVehicles)
	}
}

func congestionIndex(avgSpeed float64) float64 {
	return congestionIndexObserved(avgSpeed, avgSpeed > 0)
}

func congestionIndexObserved(avgSpeed float64, observed bool) float64 {
	if !observed || avgSpeed < 0 {
		return 0
	}
	// The current event contract has no road capacity or speed-limit field.
	// Volume therefore cannot be a comparable congestion input: summing it
	// over a longer trend bucket would inflate the score even when speed is
	// unchanged. Keep volume as its own metric and normalize speed against a
	// configurable free-flow reference.
	baseline := 100.0
	if configured, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("TRAFFIC_FREE_FLOW_SPEED_KMH")), 64); err == nil && configured > 0 {
		baseline = configured
	}
	value := (baseline - avgSpeed) / baseline * 100
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return round(value, 1)
}

func statusComment(status string) string {
	if status == "acknowledged" {
		return "已转交现场处置"
	}
	return "已确认现场恢复"
}

func round(value float64, digits int) float64 {
	pow := math.Pow10(digits)
	return math.Round(value*pow) / pow
}

func ptr[T any](value T) *T { return &value }
