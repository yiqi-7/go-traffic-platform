package model

import "time"

type Event struct {
	ID              string    `json:"id"`
	IntersectionID  string    `json:"intersectionId"`
	EventTime       time.Time `json:"eventTime"`
	VehicleCount    int       `json:"vehicleCount"`
	AvgSpeed        float64   `json:"avgSpeed"`
	Source          string    `json:"source"`
	WindowSeconds   int       `json:"windowSeconds,omitempty"`
	MeasurementKind string    `json:"measurementKind,omitempty"`
}

type AggregatePoint struct {
	WindowStart     time.Time `json:"windowStart"`
	TotalVehicles   int       `json:"totalVehicles"`
	AvgSpeed        float64   `json:"avgSpeed"`
	CongestionIndex float64   `json:"congestionIndex"`
}

type Intersection struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Zone       string  `json:"zone"`
	Direction  string  `json:"direction"`
	Latitude   float64 `json:"latitude,omitempty"`
	Longitude  float64 `json:"longitude,omitempty"`
	ExternalID string  `json:"externalId,omitempty"`
	Source     string  `json:"source,omitempty"`
}

type IntersectionSummary struct {
	WindowSeconds   int     `json:"windowSeconds,omitempty"`
	Rank            int     `json:"rank"`
	IntersectionID  string  `json:"intersectionId"`
	Name            string  `json:"name"`
	Zone            string  `json:"zone"`
	TotalVehicles   int     `json:"totalVehicles"`
	AvgSpeed        float64 `json:"avgSpeed"`
	CongestionIndex float64 `json:"congestionIndex"`
	Status          string  `json:"status"`
	UpdatedAt       string  `json:"updatedAt"`
}

type Alert struct {
	ID               int        `json:"id"`
	IntersectionID   string     `json:"intersectionId"`
	IntersectionName string     `json:"intersectionName"`
	Level            string     `json:"level"`
	RuleCode         string     `json:"ruleCode"`
	Status           string     `json:"status"`
	Message          string     `json:"message"`
	TriggeredAt      time.Time  `json:"triggeredAt"`
	ResolvedAt       *time.Time `json:"resolvedAt,omitempty"`
}

type AlertHistory struct {
	ID         int       `json:"id"`
	AlertID    int       `json:"alertId"`
	FromStatus string    `json:"fromStatus"`
	ToStatus   string    `json:"toStatus"`
	Operator   string    `json:"operator"`
	Comment    string    `json:"comment"`
	CreatedAt  time.Time `json:"createdAt"`
}

type AlertAction struct {
	Operator string `json:"operator,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

type ImportJob struct {
	ID           int           `json:"id"`
	Filename     string        `json:"filename"`
	Status       string        `json:"status"`
	TotalRows    int           `json:"totalRows"`
	SuccessRows  int           `json:"successRows"`
	FailedRows   int           `json:"failedRows"`
	Progress     int           `json:"progress"`
	ErrorMessage string        `json:"errorMessage,omitempty"`
	CreatedAt    time.Time     `json:"createdAt"`
	StartedAt    *time.Time    `json:"startedAt,omitempty"`
	CompletedAt  *time.Time    `json:"completedAt,omitempty"`
	Errors       []ImportError `json:"errors,omitempty"`
}

type ImportError struct {
	RowNumber  int    `json:"rowNumber"`
	RawContent string `json:"rawContent,omitempty"`
	Message    string `json:"message"`
}

type DataSourceSummary struct {
	Name        string `json:"name"`
	EventCount  int    `json:"eventCount"`
	LatestEvent string `json:"latestEvent,omitempty"`
}

// ExternalSourceStatus describes a configured upstream provider. It is kept
// separate from DataSourceSummary because camera metadata sources do not
// create traffic metric events.
type ExternalSourceStatus struct {
	Name              string               `json:"name"`
	Kind              string               `json:"kind"`
	Configured        bool                 `json:"configured"`
	Enabled           bool                 `json:"enabled"`
	Healthy           bool                 `json:"healthy"`
	SyncState         string               `json:"syncState,omitempty"`
	StationsTotal     int                  `json:"stationsTotal"`
	StationsAvailable int                  `json:"stationsAvailable"`
	StationFailures   []StationSyncFailure `json:"stationFailures,omitempty"`
	LastSuccessAt     *time.Time           `json:"lastSuccessAt,omitempty"`
	LastError         string               `json:"lastError,omitempty"`
	RecordsObserved   int                  `json:"recordsObserved"`
	RecordsInserted   int                  `json:"recordsInserted"`
	RecordsDuplicate  int                  `json:"recordsDuplicate"`
	RecordsRejected   int                  `json:"recordsRejected"`
	LastAttemptAt     *time.Time           `json:"lastAttemptAt,omitempty"`
}

// StationSyncFailure describes a configured station that did not contribute
// a complete, fresh observation during the latest provider sync.
type StationSyncFailure struct {
	StationID int    `json:"stationId"`
	Reason    string `json:"reason"`
}

type DataStatus struct {
	ActiveMetricSource string                 `json:"activeMetricSource,omitempty"`
	Storage            string                 `json:"storage"`
	Persistent         bool                   `json:"persistent"`
	Database           string                 `json:"database"`
	LastPersisted      *time.Time             `json:"lastPersisted,omitempty"`
	PersistenceError   string                 `json:"persistenceError,omitempty"`
	DataSources        []DataSourceSummary    `json:"dataSources"`
	ExternalSources    []ExternalSourceStatus `json:"externalSources"`
	DemoEnabled        bool                   `json:"demoEnabled"`
	TotalEvents        int                    `json:"totalEvents"`
	ActiveAlerts       int                    `json:"activeAlerts"`
	ResolvedAlerts     int                    `json:"resolvedAlerts"`
	ImportTotal        int                    `json:"importTotal"`
	ImportSucceeded    int                    `json:"importSucceeded"`
	AggregationRuns    int                    `json:"aggregationRuns"`
	AggregationFailed  int                    `json:"aggregationFailed"`
	RequestCount       int64                  `json:"requestCount"`
	RequestErrors      int64                  `json:"requestErrors"`
	DashboardRequests  int64                  `json:"dashboardRequests"`
	DashboardLatencyMs float64                `json:"dashboardLatencyMs"`
	EventRejected      int64                  `json:"eventRejected"`
	LastRequestAt      *time.Time             `json:"lastRequestAt,omitempty"`
}

type AggregationRun struct {
	ID            int        `json:"id"`
	TaskName      string     `json:"taskName"`
	WindowType    string     `json:"windowType"`
	WindowStart   time.Time  `json:"windowStart"`
	WindowEnd     time.Time  `json:"windowEnd"`
	Status        string     `json:"status"`
	ProcessedRows int        `json:"processedRows"`
	StartedAt     *time.Time `json:"startedAt,omitempty"`
	CompletedAt   *time.Time `json:"completedAt,omitempty"`
	DurationMs    int64      `json:"durationMs"`
	ErrorMessage  string     `json:"errorMessage,omitempty"`
}

type Overview struct {
	WindowSeconds   int                 `json:"windowSeconds,omitempty"`
	CountNormalized bool                `json:"countNormalized,omitempty"`
	TotalVehicles   int                 `json:"totalVehicles"`
	ActiveAlerts    int                 `json:"activeAlerts"`
	AvgSpeed        float64             `json:"avgSpeed"`
	CongestionIndex float64             `json:"congestionIndex"`
	Hotspot         IntersectionSummary `json:"hotspot"`
	UpdatedAt       time.Time           `json:"updatedAt"`
	DataFreshness   string              `json:"dataFreshness"`
}

type TrendPoint struct {
	HasData         bool    `json:"hasData"`
	Label           string  `json:"label"`
	Timestamp       string  `json:"timestamp"`
	TotalVehicles   int     `json:"totalVehicles"`
	AvgSpeed        float64 `json:"avgSpeed"`
	CongestionIndex float64 `json:"congestionIndex"`
}

type TrendResponse struct {
	IntervalSeconds int          `json:"intervalSeconds"`
	Metric          string       `json:"metric"`
	Range           string       `json:"range"`
	Points          []TrendPoint `json:"points"`
	Delta           float64      `json:"delta"`
	Unit            string       `json:"unit"`
	UpdatedAt       time.Time    `json:"updatedAt"`
}

// TrendQuery describes a completed-window trend request. StartTime and
// EndTime are optional so the original range presets remain compatible.
type TrendQuery struct {
	Range          string
	Metric         string
	Interval       string
	IntersectionID string
	// Region filters by the normalized Intersection.Zone value. An empty
	// region keeps the historical all-regions behaviour.
	Region    string
	StartTime *time.Time
	EndTime   *time.Time
}
