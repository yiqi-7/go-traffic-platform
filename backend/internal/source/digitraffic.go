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

// DigitrafficStation is a real monitoring location with geometry and the
// four fixed five-minute sensors required for a complete directional event.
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
// audit. vehicleCount is an estimate because kpl/h is divided by 12 for a
// five-minute window; the original flow rate is retained.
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
	for _, event := range c.snapshot.Events {
		if time.Since(event.WindowEnd) > 10*time.Minute {
			status.Healthy = false
			status.LastError = fmt.Sprintf("Digitraffic data is stale: window ended at %s", event.WindowEnd.UTC().Format(time.RFC3339))
			break
		}
	}
	return status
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

// Sync fetches metadata and selected station data. Only fixed 5-minute pairs
// with matching start/end timestamps are emitted. Sliding-window values,
// missing directions, and stale data are omitted or fail the sync.
func (c *DigitrafficClient) Sync(ctx context.Context) (DigitrafficSnapshot, error) {
	if c == nil {
		return DigitrafficSnapshot{}, errors.New("Digitraffic source is disabled")
	}
	attempted := time.Now().UTC()
	c.mu.Lock()
	c.status.LastAttemptAt = &attempted
	c.mu.Unlock()
	stations, err := c.FetchStations(ctx)
	if err != nil {
		return c.fail(err)
	}
	selected := selectDigitrafficStations(stations, c.cfg)
	if len(selected) != len(c.cfg.StationIDs) {
		return c.fail(errors.New("Digitraffic source has no selected station with complete fixed sensors"))
	}
	events := make([]DigitrafficEvent, 0, len(selected)*2)
	var latest time.Time
	for _, station := range selected {
		values, updated, fetchErr := c.FetchStationData(ctx, station.ID)
		if fetchErr != nil {
			return c.fail(fetchErr)
		}
		if updated.After(latest) {
			latest = updated
		}
		generated := buildDigitrafficEvents(station, values, c.cfg.SourceName)
		if len(generated) < 2 {
			return c.fail(fmt.Errorf("Digitraffic station %d has incomplete directional pair", station.ID))
		}
		for _, event := range generated {
			if time.Since(event.WindowEnd) > 10*time.Minute {
				return c.fail(fmt.Errorf("Digitraffic station %d measurements are more than 10 minutes old", station.ID))
			}
		}
		events = append(events, generated...)
	}
	if len(events) == 0 {
		return c.fail(errors.New("Digitraffic source returned no complete fixed 5-minute events"))
	}
	if !latest.IsZero() && time.Since(latest) > 10*time.Minute {
		return c.fail(fmt.Errorf("Digitraffic data is stale: updated at %s", latest.UTC().Format(time.RFC3339)))
	}
	snapshot := DigitrafficSnapshot{Stations: selected, Events: events}
	if !latest.IsZero() {
		snapshot.DataUpdatedTime = &latest
	}
	now := time.Now().UTC()
	c.mu.Lock()
	c.status.Healthy = true
	c.status.LastError = ""
	c.status.LastSuccessAt = &now
	c.status.RecordsObserved = len(events)
	c.snapshot = snapshot
	c.mu.Unlock()
	return snapshot, nil
}

func (c *DigitrafficClient) fail(err error) (DigitrafficSnapshot, error) {
	c.mu.Lock()
	c.status.Healthy = false
	c.status.LastError = err.Error()
	c.mu.Unlock()
	return DigitrafficSnapshot{}, err
}

func (c *DigitrafficClient) FetchStations(ctx context.Context) ([]DigitrafficStation, error) {
	// The collection endpoint omits direction destinations and municipality;
	// selected station detail endpoints provide the authoritative metadata.
	stations := make([]DigitrafficStation, 0, len(c.cfg.StationIDs))
	for _, id := range c.cfg.StationIDs {
		body, err := c.get(ctx, strings.TrimRight(c.cfg.StationsURL, "/")+"/"+strconv.Itoa(id))
		if err != nil {
			return nil, err
		}
		var feature digitrafficFeature
		if err := json.Unmarshal(body, &feature); err != nil {
			return nil, errors.New("decode Digitraffic station metadata failed")
		}
		properties := feature.Properties
		if properties.ID == 0 {
			properties.ID = feature.ID
		}
		coordinates := feature.Geometry.Coordinates
		if properties.ID != id || len(coordinates) < 2 || coordinates[0] < -180 || coordinates[0] > 180 || coordinates[1] < -90 || coordinates[1] > 90 {
			return nil, fmt.Errorf("Digitraffic station %d metadata is invalid", id)
		}
		if !strings.EqualFold(strings.TrimSpace(properties.CollectionStatus), "GATHERING") {
			return nil, fmt.Errorf("Digitraffic station %d is not gathering data", id)
		}
		for _, sensorID := range []int{5016, 5019, 5022, 5025} {
			present := false
			for _, advertised := range properties.Sensors {
				if sensorID == advertised {
					present = true
					break
				}
			}
			if !present {
				return nil, fmt.Errorf("Digitraffic station %d does not provide all fixed 5-minute flow and speed sensors", id)
			}
		}
		stations = append(stations, DigitrafficStation{
			ID: properties.ID, TMSNumber: properties.TMSNumber, ExternalID: "digitraffic-tms:" + strconv.Itoa(properties.ID), Name: properties.Name,
			Municipality: properties.Municipality, RoadNumber: properties.RoadAddress.RoadNumber,
			Latitude: coordinates[1], Longitude: coordinates[0], Bearing: properties.Bearing,
			Direction1: properties.Direction1Municipality, Direction2: properties.Direction2Municipality,
			FlowSensor1: DigitrafficFlowSensor1, FlowSensor2: DigitrafficFlowSensor2,
			SpeedSensor1: DigitrafficSpeedSensor1, SpeedSensor2: DigitrafficSpeedSensor2,
			Intersection1: digitrafficIntersectionID(c.cfg.SourceName, properties.ID, 1),
			Intersection2: digitrafficIntersectionID(c.cfg.SourceName, properties.ID, 2),
		})
	}
	return stations, nil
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
	updated, err := time.Parse(time.RFC3339, raw.DataUpdatedTime)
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
		if !stationHasCompleteSensors(station) {
			continue
		}
		selected = append(selected, station)
	}
	return selected
}

func stationHasCompleteSensors(station DigitrafficStation) bool {
	return station.FlowSensor1 > 0 && station.FlowSensor2 > 0 && station.SpeedSensor1 > 0 && station.SpeedSensor2 > 0
}

func buildDigitrafficEvents(station DigitrafficStation, values []digitrafficSensorValue, sourceName string) []DigitrafficEvent {
	byID := make(map[int][]digitrafficSensorValue)
	for _, value := range values {
		if value.Value < 0 || (value.Unit != "kpl/h" && value.Unit != "km/h") {
			continue
		}
		byID[value.ID] = append(byID[value.ID], value)
	}
	events := make([]DigitrafficEvent, 0, 2)
	for index, sensorIDs := range [][2]int{{station.FlowSensor1, station.SpeedSensor1}, {station.FlowSensor2, station.SpeedSensor2}} {
		direction := index + 1
		for _, flow := range byID[sensorIDs[0]] {
			if flow.TimeWindowStart == "" || flow.TimeWindowEnd == "" || flow.Unit != "kpl/h" || flow.StationID != station.ID {
				continue
			}
			start, startErr := time.Parse(time.RFC3339, flow.TimeWindowStart)
			end, endErr := time.Parse(time.RFC3339, flow.TimeWindowEnd)
			if startErr != nil || endErr != nil || end.Sub(start) != 5*time.Minute || !start.Equal(start.Truncate(5*time.Minute)) || end.After(time.Now().UTC().Add(time.Minute)) {
				continue
			}
			for _, speed := range byID[sensorIDs[1]] {
				if speed.TimeWindowStart != flow.TimeWindowStart || speed.TimeWindowEnd != flow.TimeWindowEnd || speed.Unit != "km/h" || speed.StationID != station.ID {
					continue
				}
				intersection := station.Intersection1
				if direction == 2 {
					intersection = station.Intersection2
				}
				count := int(math.Round(flow.Value / 12))
				id := fmt.Sprintf("%s:%d:%d:%d", sourceName, station.ID, direction, start.Unix())
				events = append(events, DigitrafficEvent{
					Event:     model.Event{ID: id, IntersectionID: intersection, EventTime: start.UTC(), VehicleCount: count, AvgSpeed: speed.Value, Source: sourceName},
					StationID: station.ID, Direction: direction, FlowRateKplH: flow.Value, CountEstimated: true,
					WindowStart: start.UTC(), WindowEnd: end.UTC(), FlowSensorID: flow.ID, SpeedSensorID: speed.ID,
				})
				break
			}
		}
	}
	return events
}

func digitrafficIntersectionID(sourceName string, stationID, direction int) string {
	return fmt.Sprintf("%s:%d:%d", sourceName, stationID, direction)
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
