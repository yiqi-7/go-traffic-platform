package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"traffic-platform/internal/model"
)

const (
	DefaultDigitrafficStationsURL = "https://tie.digitraffic.fi/api/tms/v1/stations"
	DefaultDigitrafficDataURL     = "https://tie.digitraffic.fi/api/tms/v1/stations"
	DigitrafficSourceName         = "digitraffic-lapinjarvi"
	DigitrafficFlowSensor1        = 5016
	DigitrafficFlowSensor2        = 5019
	DigitrafficSpeedSensor1       = 5022
	DigitrafficSpeedSensor2       = 5025
)

// DigitrafficConfig controls the public Finnish Digitraffic TMS adapter.
// The endpoint is public, but an identifying User-Agent is sent for fair use.
type DigitrafficConfig struct {
	Enabled      bool
	StationsURL  string
	DataURL      string
	Municipality string
	StationIDs   []int
	SourceName   string
	Interval     time.Duration
	Timeout      time.Duration
	UserAgent    string
}

func DigitrafficConfigFromEnv() DigitrafficConfig {
	cfg := DigitrafficConfig{
		Enabled:      isTrue(os.Getenv("DIGITRAFFIC_SOURCE_ENABLED")),
		StationsURL:  valueOr(os.Getenv("DIGITRAFFIC_STATIONS_URL"), DefaultDigitrafficStationsURL),
		DataURL:      valueOr(os.Getenv("DIGITRAFFIC_DATA_URL"), DefaultDigitrafficDataURL),
		Municipality: strings.TrimSpace(os.Getenv("DIGITRAFFIC_MUNICIPALITY")),
		SourceName:   valueOr(os.Getenv("DIGITRAFFIC_SOURCE_NAME"), DigitrafficSourceName),
		Interval:     parseDurationEnv("DIGITRAFFIC_SOURCE_INTERVAL", time.Minute),
		Timeout:      parseDurationEnv("DIGITRAFFIC_SOURCE_TIMEOUT", 15*time.Second),
		UserAgent:    valueOr(os.Getenv("DIGITRAFFIC_USER_AGENT"), "GoTrafficPlatform/1.0 (traffic data integration)"),
	}
	if raw := strings.TrimSpace(os.Getenv("DIGITRAFFIC_STATION_IDS")); raw != "" {
		for _, item := range strings.Split(raw, ",") {
			if id, err := strconv.Atoi(strings.TrimSpace(item)); err == nil && id > 0 {
				cfg.StationIDs = append(cfg.StationIDs, id)
			}
		}
	}
	if len(cfg.StationIDs) == 0 {
		cfg.StationIDs = []int{23014, 23015}
	}
	return cfg
}

// DigitrafficStation is a real monitoring location with geometry. Sensor IDs
// are populated with the pair selected from the latest response; they are
// intentionally not fixed because Digitraffic uses different sensor layouts
// for different station families (for example 5-minute and 60-minute TMS).
type DigitrafficStation struct {
	ID            int     `json:"id"`
	TMSNumber     int     `json:"tmsNumber"`
	ExternalID    string  `json:"externalId"`
	Name          string  `json:"name"`
	Municipality  string  `json:"municipality"`
	RoadNumber    int     `json:"roadNumber"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
	Bearing       int     `json:"bearing"`
	Direction1    string  `json:"direction1"`
	Direction2    string  `json:"direction2"`
	FlowSensor1   int     `json:"flowSensor1"`
	FlowSensor2   int     `json:"flowSensor2"`
	SpeedSensor1  int     `json:"speedSensor1"`
	SpeedSensor2  int     `json:"speedSensor2"`
	Intersection1 string  `json:"intersectionId1"`
	Intersection2 string  `json:"intersectionId2"`
}

// DigitrafficEvent carries the normalized event and source measurements for
// audit. FlowRateKplH is an hourly rate; VehicleCount is scaled to the actual
// observation window and CountEstimated is true when the window is shorter
// than one hour.
type DigitrafficEvent struct {
	Event          model.Event `json:"event"`
	StationID      int         `json:"stationId"`
	Direction      int         `json:"direction"`
	FlowRateKplH   float64     `json:"flowRateKplH"`
	CountEstimated bool        `json:"countEstimated"`
	WindowStart    time.Time   `json:"windowStart"`
	WindowEnd      time.Time   `json:"windowEnd"`
	FlowSensorID   int         `json:"flowSensorId"`
	SpeedSensorID  int         `json:"speedSensorId"`
}

type DigitrafficSnapshot struct {
	Stations        []DigitrafficStation `json:"stations"`
	Events          []DigitrafficEvent   `json:"events"`
	DataUpdatedTime *time.Time           `json:"dataUpdatedTime,omitempty"`
}

type DigitrafficClient struct {
	cfg        DigitrafficConfig
	httpClient *http.Client
	mu         sync.RWMutex
	status     Status
	snapshot   DigitrafficSnapshot
}

func NewDigitrafficClient(cfg DigitrafficConfig) (*DigitrafficClient, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if cfg.StationsURL == "" {
		cfg.StationsURL = DefaultDigitrafficStationsURL
	}
	if cfg.DataURL == "" {
		cfg.DataURL = DefaultDigitrafficDataURL
	}
	if len(cfg.StationIDs) == 0 {
		cfg.StationIDs = []int{23014, 23015}
	}
	if err := validateDigitrafficURL(cfg.StationsURL); err != nil {
		return nil, fmt.Errorf("Digitraffic stations URL: %w", err)
	}
	if err := validateDigitrafficURL(cfg.DataURL); err != nil {
		return nil, fmt.Errorf("Digitraffic data URL: %w", err)
	}
	if cfg.SourceName == "" {
		cfg.SourceName = DigitrafficSourceName
	}
	if strings.EqualFold(cfg.SourceName, "simulator") {
		return nil, errors.New("Digitraffic source name cannot be simulator")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	if cfg.Interval <= 0 {
		cfg.Interval = time.Minute
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "GoTrafficPlatform/1.0"
	}
	return &DigitrafficClient{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: cfg.Timeout},
		status:     Status{Name: cfg.SourceName, Kind: "digitraffic-tms", Configured: true, Enabled: true},
	}, nil
}

func (c *DigitrafficClient) Config() DigitrafficConfig { return c.cfg }

func (c *DigitrafficClient) Status() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	status := c.status
	status.StationFailures = append([]model.StationSyncFailure(nil), c.status.StationFailures...)
	if status.SyncState == "" || status.SyncState == "failed" {
		return status
	}
	available, staleStations := digitrafficStationAvailability(c.snapshot.Events)
	status.StationsAvailable = available
	if available == 0 {
		status.SyncState = "failed"
		status.Healthy = false
	} else if available < status.StationsTotal || len(status.StationFailures) > 0 || status.LastError != "" {
		status.SyncState = "partial"
		status.Healthy = false
	} else {
		status.SyncState = "ok"
		status.Healthy = status.LastError == ""
	}
	if available < c.status.StationsAvailable {
		for _, stationID := range staleStations {
			if !hasStationFailure(status.StationFailures, stationID) {
				status.StationFailures = append(status.StationFailures, model.StationSyncFailure{StationID: stationID, Reason: "measurements are stale or directionally incomplete"})
			}
		}
		staleError := "Digitraffic data is stale: one or more complete station measurements expired"
		if status.LastError == "" {
			status.LastError = staleError
		} else if !strings.Contains(status.LastError, staleError) {
			status.LastError += "; " + staleError
		}
	}
	return status
}

func freshDigitrafficStations(events []DigitrafficEvent) int {
	available, _ := digitrafficStationAvailability(events)
	return available
}

func digitrafficStationAvailability(events []DigitrafficEvent) (int, []int) {
	directionsByStation := make(map[int]map[int]DigitrafficEvent)
	for _, event := range events {
		byDirection := directionsByStation[event.StationID]
		if byDirection == nil {
			byDirection = make(map[int]DigitrafficEvent, 2)
			directionsByStation[event.StationID] = byDirection
		}
		if event.Direction == 1 || event.Direction == 2 {
			byDirection[event.Direction] = event
		}
	}
	available := 0
	staleStations := make([]int, 0)
	for stationID, directions := range directionsByStation {
		first, hasFirst := directions[1]
		second, hasSecond := directions[2]
		if hasFirst && hasSecond && first.WindowStart.Equal(second.WindowStart) && first.WindowEnd.Equal(second.WindowEnd) &&
			time.Since(first.WindowEnd) <= digitrafficStaleAfter(first) && time.Since(second.WindowEnd) <= digitrafficStaleAfter(second) {
			available++
		} else {
			staleStations = append(staleStations, stationID)
		}
	}
	sort.Ints(staleStations)
	return available, staleStations
}

// RecordSyncResult records insertion and deduplication outcomes from the store.
func (c *DigitrafficClient) RecordSyncResult(inserted, duplicate, rejected int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.status.RecordsInserted += maxNonNegative(inserted)
	c.status.RecordsDuplicate += maxNonNegative(duplicate)
	c.status.RecordsRejected += maxNonNegative(rejected)
	if rejected > 0 {
		c.status.Healthy = false
		c.status.SyncState = "partial"
		if inserted <= 0 && duplicate <= 0 {
			c.status.SyncState = "failed"
			c.status.StationsAvailable = 0
		}
		c.status.LastError = fmt.Sprintf("%d Digitraffic events rejected by platform mapping", rejected)
	}
	c.mu.Unlock()
}

func (c *DigitrafficClient) Snapshot() DigitrafficSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := c.snapshot
	out.Stations = append([]DigitrafficStation(nil), c.snapshot.Stations...)
	out.Events = append([]DigitrafficEvent(nil), c.snapshot.Events...)
	return out
}

// Sync fetches metadata and selected station data. Complete fixed directional
// flow/speed pairs are selected dynamically from the sensor names and units.
// Five-minute pairs are preferred; stations that only publish a complete
// sixty-minute pair are accepted as a fallback.
func (c *DigitrafficClient) Sync(ctx context.Context) (DigitrafficSnapshot, error) {
	if c == nil {
		return DigitrafficSnapshot{}, errors.New("Digitraffic source is disabled")
	}
	attempted := time.Now().UTC()
	c.mu.Lock()
	c.status.LastAttemptAt = &attempted
	c.mu.Unlock()
	stations, metadataFailures := c.fetchStations(ctx)
	selected := selectDigitrafficStations(stations, c.cfg)
	events := make([]DigitrafficEvent, 0, len(selected)*2)
	failures := append([]model.StationSyncFailure(nil), metadataFailures...)
	selectedIDs := make(map[int]bool, len(selected))
	for _, station := range selected {
		selectedIDs[station.ID] = true
	}
	for _, station := range stations {
		if !selectedIDs[station.ID] {
			failures = append(failures, model.StationSyncFailure{StationID: station.ID, Reason: "station is outside the configured municipality"})
		}
	}
	stationsTotal := len(c.cfg.StationIDs)
	if stationsTotal == 0 {
		stationsTotal = len(stations) + len(metadataFailures)
	}
	var latest time.Time
	for stationIndex := range selected {
		station := selected[stationIndex]
		values, updated, fetchErr := c.FetchStationData(ctx, station.ID)
		if fetchErr != nil {
			failures = append(failures, model.StationSyncFailure{StationID: station.ID, Reason: fetchErr.Error()})
			continue
		}
		generated := buildDigitrafficEvents(station, values, c.cfg.SourceName)
		if len(generated) < 2 {
			failures = append(failures, model.StationSyncFailure{StationID: station.ID, Reason: "incomplete directional pair"})
			continue
		}
		stale := false
		for _, event := range generated {
			if time.Since(event.WindowEnd) > digitrafficStaleAfter(event) {
				stale = true
				break
			}
		}
		if stale {
			failures = append(failures, model.StationSyncFailure{StationID: station.ID, Reason: "measurements are stale"})
			continue
		}
		if updated.After(latest) {
			latest = updated
		}
		applyDigitrafficSensorSelection(&station, generated)
		selected[stationIndex] = station
		events = append(events, generated...)
	}
	if len(events) == 0 {
		if len(failures) == 0 {
			if len(selected) == 0 {
				return c.failSync(errors.New("Digitraffic source has no station metadata for the configured region"), stationsTotal, failures)
			}
			for _, station := range selected {
				failures = append(failures, model.StationSyncFailure{StationID: station.ID, Reason: "no complete directional events"})
			}
		}
		return c.failSync(fmt.Errorf("Digitraffic sync failed: %s", formatStationFailures(failures)), stationsTotal, failures)
	}
	if !latest.IsZero() && time.Since(latest) > digitrafficStaleAfterEvents(events) {
		staleErr := fmt.Errorf("Digitraffic data is stale: updated at %s", latest.UTC().Format(time.RFC3339))
		failedStations := make(map[int]bool, len(failures))
		for _, failure := range failures {
			failedStations[failure.StationID] = true
		}
		for _, event := range events {
			if !failedStations[event.StationID] {
				failures = append(failures, model.StationSyncFailure{StationID: event.StationID, Reason: "measurements are stale"})
				failedStations[event.StationID] = true
			}
		}
		return c.failSync(staleErr, stationsTotal, failures)
	}
	snapshot := DigitrafficSnapshot{Stations: selected, Events: events}
	if !latest.IsZero() {
		snapshot.DataUpdatedTime = &latest
	}
	now := time.Now().UTC()
	available := freshDigitrafficStations(events)
	c.mu.Lock()
	c.status.Healthy = len(failures) == 0
	c.status.SyncState = "ok"
	if len(failures) > 0 {
		c.status.SyncState = "partial"
		c.status.LastError = fmt.Sprintf("Digitraffic partial sync: %s", formatStationFailures(failures))
	} else {
		c.status.LastError = ""
	}
	c.status.StationsTotal = stationsTotal
	c.status.StationsAvailable = available
	c.status.StationFailures = append([]model.StationSyncFailure(nil), failures...)
	c.status.LastSuccessAt = &now
	c.status.RecordsObserved = len(events)
	c.snapshot = snapshot
	c.mu.Unlock()
	return snapshot, nil
}

func (c *DigitrafficClient) failSync(err error, total int, failures []model.StationSyncFailure) (DigitrafficSnapshot, error) {
	c.mu.Lock()
	c.status.Healthy = false
	c.status.SyncState = "failed"
	c.status.StationsTotal = total
	c.status.StationsAvailable = 0
	c.status.StationFailures = append([]model.StationSyncFailure(nil), failures...)
	c.status.LastError = err.Error()
	c.mu.Unlock()
	return DigitrafficSnapshot{}, err
}

func (c *DigitrafficClient) FetchStations(ctx context.Context) ([]DigitrafficStation, error) {
	stations, failures := c.fetchStations(ctx)
	if len(stations) == 0 {
		if len(failures) > 0 {
			return nil, errors.New(formatStationFailures(failures))
		}
		return nil, errors.New("Digitraffic source has no available station metadata")
	}
	return stations, nil
}

func (c *DigitrafficClient) fetchStations(ctx context.Context) ([]DigitrafficStation, []model.StationSyncFailure) {
	// The collection endpoint omits direction destinations and municipality;
	// selected station detail endpoints provide the authoritative metadata.
	stations := make([]DigitrafficStation, 0, len(c.cfg.StationIDs))
	metadataFailures := make([]model.StationSyncFailure, 0)
	for _, id := range c.cfg.StationIDs {
		body, err := c.get(ctx, strings.TrimRight(c.cfg.StationsURL, "/")+"/"+strconv.Itoa(id))
		if err != nil {
			metadataFailures = append(metadataFailures, model.StationSyncFailure{StationID: id, Reason: err.Error()})
			continue
		}
		var feature digitrafficFeature
		if err := json.Unmarshal(body, &feature); err != nil {
			metadataFailures = append(metadataFailures, model.StationSyncFailure{StationID: id, Reason: "decode metadata failed"})
			continue
		}
		properties := feature.Properties
		if properties.ID == 0 {
			properties.ID = feature.ID
		}
		coordinates := feature.Geometry.Coordinates
		if properties.ID != id || len(coordinates) < 2 || coordinates[0] < -180 || coordinates[0] > 180 || coordinates[1] < -90 || coordinates[1] > 90 {
			metadataFailures = append(metadataFailures, model.StationSyncFailure{StationID: id, Reason: "metadata is invalid"})
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(properties.CollectionStatus), "GATHERING") {
			metadataFailures = append(metadataFailures, model.StationSyncFailure{StationID: id, Reason: "station is not gathering data"})
			continue
		}
		// Sensor IDs are selected from the live data response below. Metadata
		// only advertises IDs and cannot tell us which family is complete.
		stations = append(stations, DigitrafficStation{
			ID: properties.ID, TMSNumber: properties.TMSNumber, ExternalID: "digitraffic-tms:" + strconv.Itoa(properties.ID), Name: properties.Name,
			Municipality: properties.Municipality, RoadNumber: properties.RoadAddress.RoadNumber,
			Latitude: coordinates[1], Longitude: coordinates[0], Bearing: properties.Bearing,
			Direction1: properties.Direction1Municipality, Direction2: properties.Direction2Municipality,
			Intersection1: digitrafficIntersectionID(c.cfg.SourceName, properties.ID, 1),
			Intersection2: digitrafficIntersectionID(c.cfg.SourceName, properties.ID, 2),
		})
	}
	return stations, metadataFailures
}

func formatStationFailures(failures []model.StationSyncFailure) string {
	items := make([]string, 0, len(failures))
	for _, failure := range failures {
		items = append(items, fmt.Sprintf("station %d: %s", failure.StationID, failure.Reason))
	}
	return strings.Join(items, "; ")
}

func hasStationFailure(failures []model.StationSyncFailure, stationID int) bool {
	for _, failure := range failures {
		if failure.StationID == stationID {
			return true
		}
	}
	return false
}

func (c *DigitrafficClient) FetchStationData(ctx context.Context, stationID int) ([]digitrafficSensorValue, time.Time, error) {
	endpoint := strings.TrimRight(c.cfg.DataURL, "/") + "/" + strconv.Itoa(stationID) + "/data"
	body, err := c.get(ctx, endpoint)
	if err != nil {
		return nil, time.Time{}, err
	}
	var raw digitrafficDataResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, time.Time{}, fmt.Errorf("decode Digitraffic station %d data: %w", stationID, err)
	}
	if raw.ID != stationID {
		return nil, time.Time{}, fmt.Errorf("Digitraffic station %d data has a mismatched station id", stationID)
	}
	updated, err := parseDigitrafficTime(raw.DataUpdatedTime)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("Digitraffic station %d has invalid update time", stationID)
	}
	return raw.SensorValues, updated, nil
}

func (c *DigitrafficClient) get(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("create Digitraffic request failed")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Digitraffic-User", c.cfg.UserAgent)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, errors.New("Digitraffic request failed")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil {
		return nil, errors.New("read Digitraffic response failed")
	}
	if len(body) > 8<<20 {
		return nil, errors.New("Digitraffic response exceeds 8 MB")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Digitraffic source returned HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func selectDigitrafficStations(stations []DigitrafficStation, cfg DigitrafficConfig) []DigitrafficStation {
	ids := make(map[int]bool, len(cfg.StationIDs))
	for _, id := range cfg.StationIDs {
		ids[id] = true
	}
	selected := make([]DigitrafficStation, 0, len(stations))
	for _, station := range stations {
		if len(ids) > 0 && !ids[station.ID] {
			continue
		}
		if cfg.Municipality != "" && !strings.EqualFold(strings.TrimSpace(cfg.Municipality), strings.TrimSpace(station.Municipality)) {
			continue
		}
		selected = append(selected, station)
	}
	return selected
}

func buildDigitrafficEvents(station DigitrafficStation, values []digitrafficSensorValue, sourceName string) []DigitrafficEvent {
	// A station can advertise several sensor families. Build all complete
	// fixed directional pairs, then retain the best (5-minute before
	// 60-minute) pair for each direction.
	type measurement struct {
		value digitrafficSensorValue
		start time.Time
		end   time.Time
		dir   int
		fixed bool
	}
	flows := make([]measurement, 0)
	speeds := make([]measurement, 0)
	for _, value := range values {
		if value.StationID != station.ID || value.Value < 0 || math.IsNaN(value.Value) || math.IsInf(value.Value, 0) {
			continue
		}
		if value.TimeWindowStart == "" || value.TimeWindowEnd == "" {
			continue
		}
		start, startErr := parseDigitrafficTime(value.TimeWindowStart)
		end, endErr := parseDigitrafficTime(value.TimeWindowEnd)
		if startErr != nil || endErr != nil || !end.After(start) || end.After(time.Now().UTC().Add(time.Minute)) {
			continue
		}
		dir, duration := digitrafficDirectionalSensor(value)
		if dir == 0 || end.Sub(start) != duration || !start.Equal(start.Truncate(duration)) {
			continue
		}
		m := measurement{value: value, start: start.UTC(), end: end.UTC(), dir: dir, fixed: true}
		if value.Unit == "kpl/h" {
			flows = append(flows, m)
		}
		if value.Unit == "km/h" {
			speeds = append(speeds, m)
		}
	}
	type pair struct {
		flow, speed measurement
	}
	type windowKey struct {
		start int64
		end   int64
	}
	windows := make(map[windowKey]map[int]pair)
	for _, flow := range flows {
		window := flow.end.Sub(flow.start)
		if window != 5*time.Minute && window != time.Hour {
			continue
		}
		if !flow.fixed {
			continue
		}
		for _, speed := range speeds {
			if speed.dir != flow.dir || !speed.start.Equal(flow.start) || !speed.end.Equal(flow.end) {
				continue
			}
			if !speed.fixed {
				continue
			}
			key := windowKey{start: flow.start.Unix(), end: flow.end.Unix()}
			byDirection := windows[key]
			if byDirection == nil {
				byDirection = make(map[int]pair)
				windows[key] = byDirection
			}
			current, ok := byDirection[flow.dir]
			if !ok || flow.value.ID < current.flow.value.ID {
				byDirection[flow.dir] = pair{flow: flow, speed: speed}
			}
		}
	}
	var selectedKey windowKey
	selectedPriority := 99
	selectedStart := int64(0)
	for key, byDirection := range windows {
		if len(byDirection) < 2 {
			continue
		}
		window := time.Duration(key.end-key.start) * time.Second
		if time.Since(time.Unix(key.end, 0)) > window+10*time.Minute {
			continue
		}
		priority := 2
		if window == 5*time.Minute {
			priority = 0
		} else if window == time.Hour {
			priority = 1
		}
		if priority < selectedPriority || (priority == selectedPriority && key.start > selectedStart) {
			selectedKey = key
			selectedPriority = priority
			selectedStart = key.start
		}
	}
	best := windows[selectedKey]
	if len(best) < 2 {
		return nil
	}
	events := make([]DigitrafficEvent, 0, 2)
	for direction := 1; direction <= 2; direction++ {
		candidate, ok := best[direction]
		if !ok {
			continue
		}
		flow, speed := candidate.flow, candidate.speed
		window := flow.end.Sub(flow.start)
		count := int(math.Round(flow.value.Value * window.Hours()))
		intersection := station.Intersection1
		if direction == 2 {
			intersection = station.Intersection2
		}
		// Preserve the deployed five-minute ID format for backwards-compatible
		// idempotence. Longer windows append their duration so a five-minute and
		// sixty-minute observation that share a start timestamp cannot collide.
		id := digitrafficEventID(sourceName, station.ID, direction, flow.start, window)
		events = append(events, DigitrafficEvent{
			Event:     model.Event{ID: id, IntersectionID: intersection, EventTime: flow.start, VehicleCount: count, AvgSpeed: speed.value.Value, Source: sourceName, WindowSeconds: int(window / time.Second), MeasurementKind: "rate"},
			StationID: station.ID, Direction: direction, FlowRateKplH: flow.value.Value,
			CountEstimated: window != time.Hour, WindowStart: flow.start, WindowEnd: flow.end,
			FlowSensorID: flow.value.ID, SpeedSensorID: speed.value.ID,
		})
	}
	return events
}

func digitrafficEventID(sourceName string, stationID, direction int, start time.Time, window time.Duration) string {
	base := fmt.Sprintf("%s:%d:%d:%d", sourceName, stationID, direction, start.Unix())
	if window == 5*time.Minute {
		return base
	}
	return fmt.Sprintf("%s:%d", base, int64(window/time.Second))
}

// Accept only whole-direction sensors, not lane or vehicle-class subsets.
func digitrafficDirectionalSensor(value digitrafficSensorValue) (int, time.Duration) {
	name := strings.ToUpper(strings.TrimSpace(value.Name))
	if name == "" {
		switch {
		case value.ID == DigitrafficFlowSensor1 && value.Unit == "kpl/h", value.ID == DigitrafficSpeedSensor1 && value.Unit == "km/h":
			return 1, 5 * time.Minute
		case value.ID == DigitrafficFlowSensor2 && value.Unit == "kpl/h", value.ID == DigitrafficSpeedSensor2 && value.Unit == "km/h":
			return 2, 5 * time.Minute
		}
		return 0, 0
	}
	parts := strings.Split(name, "_")
	if len(parts) != 4 || parts[2] != "KIINTEA" || !((parts[0] == "OHITUKSET" && value.Unit == "kpl/h") || (parts[0] == "KESKINOPEUS" && value.Unit == "km/h")) {
		return 0, 0
	}
	duration := map[string]time.Duration{"5MIN": 5 * time.Minute, "60MIN": time.Hour}[parts[1]]
	direction := map[string]int{"SUUNTA1": 1, "SUUNTA2": 2}[parts[3]]
	return direction, duration
}

func applyDigitrafficSensorSelection(station *DigitrafficStation, events []DigitrafficEvent) {
	if station == nil {
		return
	}
	for _, event := range events {
		switch event.Direction {
		case 1:
			station.FlowSensor1, station.SpeedSensor1 = event.FlowSensorID, event.SpeedSensorID
		case 2:
			station.FlowSensor2, station.SpeedSensor2 = event.FlowSensorID, event.SpeedSensorID
		}
	}
}

// digitrafficStaleAfter keeps a source healthy for the duration of the
// observation window plus a ten-minute publication grace period. A 60-minute
// fixed window can therefore be published up to 70 minutes after its end,
// while a five-minute window retains a 15-minute allowance.
func digitrafficStaleAfter(event DigitrafficEvent) time.Duration {
	window := event.WindowEnd.Sub(event.WindowStart)
	if window < 0 {
		window = 0
	}
	return window + 10*time.Minute
}

func digitrafficStaleAfterEvents(events []DigitrafficEvent) time.Duration {
	allowance := 10 * time.Minute
	for _, event := range events {
		if current := digitrafficStaleAfter(event); current > allowance {
			allowance = current
		}
	}
	return allowance
}

func digitrafficIntersectionID(sourceName string, stationID, direction int) string {
	return fmt.Sprintf("%s:%d:%d", sourceName, stationID, direction)
}

// parseDigitrafficTime accepts both the RFC3339 form used by newer TMS
// responses and the legacy Finnish local timestamp form still returned by
// some station endpoints. Values without an explicit offset are interpreted
// in the Europe/Helsinki timezone before being normalized to UTC.
func parseDigitrafficTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errors.New("empty timestamp")
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed.UTC(), nil
	}
	location, err := time.LoadLocation("Europe/Helsinki")
	if err != nil {
		location = time.UTC
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "01/02/2006 15:04:05", "2006-01-02T15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, raw, location); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported timestamp %q", raw)
}

func validateDigitrafficURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
		return errors.New("URL must be absolute HTTP or HTTPS without user credentials or fragment")
	}
	return nil
}

type digitrafficStationsResponse struct {
	Type     string               `json:"type"`
	Features []digitrafficFeature `json:"features"`
}
type digitrafficFeature struct {
	ID       int `json:"id"`
	Geometry struct {
		Coordinates []float64 `json:"coordinates"`
	} `json:"geometry"`
	Properties digitrafficStationProperties `json:"properties"`
}
type digitrafficStationProperties struct {
	ID                     int    `json:"id"`
	TMSNumber              int    `json:"tmsNumber"`
	Name                   string `json:"name"`
	Municipality           string `json:"municipality"`
	CollectionStatus       string `json:"collectionStatus"`
	Bearing                int    `json:"bearing"`
	Direction1Municipality string `json:"direction1Municipality"`
	Direction2Municipality string `json:"direction2Municipality"`
	Sensors                []int  `json:"sensors"`
	RoadAddress            struct {
		RoadNumber int `json:"roadNumber"`
	} `json:"roadAddress"`
}
type digitrafficDataResponse struct {
	ID              int                      `json:"id"`
	DataUpdatedTime string                   `json:"dataUpdatedTime"`
	SensorValues    []digitrafficSensorValue `json:"sensorValues"`
}
type digitrafficSensorValue struct {
	ID              int     `json:"id"`
	StationID       int     `json:"stationId"`
	Name            string  `json:"name"`
	ShortName       string  `json:"shortName"`
	TimeWindowStart string  `json:"timeWindowStart"`
	TimeWindowEnd   string  `json:"timeWindowEnd"`
	MeasuredTime    string  `json:"measuredTime"`
	Unit            string  `json:"unit"`
	Value           float64 `json:"value"`
}
