package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	DefaultDigitrafficWeathercamStationsURL = "https://tie.digitraffic.fi/api/weathercam/v1/stations"
	DefaultDigitrafficWeathercamDataURL     = "https://tie.digitraffic.fi/api/weathercam/v1/stations/data"
	DefaultDigitrafficWeathercamImageURL    = "https://weathercam.digitraffic.fi"
	DigitrafficWeathercamSourceName         = "digitraffic-weathercam"
)

// WeathercamConfig controls the camera half of the Digitraffic source. It is
// intentionally separate from TMS events: a frame documents what was visible
// at a road location but does not itself contain a vehicle count or speed.
type WeathercamConfig struct {
	Enabled        bool
	StationsURL    string
	DataURL        string
	ImageBaseURL   string
	SourceName     string
	Interval       time.Duration
	StreamInterval time.Duration
	Timeout        time.Duration
	UserAgent      string
}

func WeathercamConfigFromEnv() WeathercamConfig {
	return WeathercamConfig{
		Enabled:        isTrue(os.Getenv("DIGITRAFFIC_WEATHERCAM_ENABLED")),
		StationsURL:    valueOr(os.Getenv("DIGITRAFFIC_WEATHERCAM_STATIONS_URL"), DefaultDigitrafficWeathercamStationsURL),
		DataURL:        valueOr(os.Getenv("DIGITRAFFIC_WEATHERCAM_DATA_URL"), DefaultDigitrafficWeathercamDataURL),
		ImageBaseURL:   valueOr(os.Getenv("DIGITRAFFIC_WEATHERCAM_IMAGE_BASE_URL"), DefaultDigitrafficWeathercamImageURL),
		SourceName:     valueOr(os.Getenv("DIGITRAFFIC_WEATHERCAM_SOURCE_NAME"), DigitrafficWeathercamSourceName),
		Interval:       parseDurationEnv("DIGITRAFFIC_WEATHERCAM_INTERVAL", 5*time.Minute),
		StreamInterval: parseDurationEnv("DIGITRAFFIC_WEATHERCAM_STREAM_INTERVAL", 30*time.Second),
		Timeout:        parseDurationEnv("DIGITRAFFIC_WEATHERCAM_TIMEOUT", 20*time.Second),
		UserAgent:      valueOr(os.Getenv("DIGITRAFFIC_USER_AGENT"), "GoTrafficPlatform/1.0 (traffic data integration)"),
	}
}

type WeathercamObservation struct {
	StationID       string    `json:"stationId"`
	StationName     string    `json:"stationName"`
	PresetID        string    `json:"presetId"`
	ImageURL        string    `json:"imageUrl"`
	ThumbnailURL    string    `json:"thumbnailUrl"`
	Latitude        float64   `json:"latitude"`
	Longitude       float64   `json:"longitude"`
	ObservedAt      time.Time `json:"observedAt"`
	CollectionState string    `json:"collectionStatus"`
}

type WeathercamSnapshot struct {
	SourceName      string                  `json:"sourceName"`
	ObservedAt      *time.Time              `json:"observedAt,omitempty"`
	DataUpdatedTime *time.Time              `json:"dataUpdatedTime,omitempty"`
	Cameras         []WeathercamObservation `json:"cameras"`
}

type WeathercamClient struct {
	cfg        WeathercamConfig
	httpClient *http.Client
	mu         sync.RWMutex
	status     Status
	snapshot   WeathercamSnapshot
}

func NewDigitrafficWeathercamClient(cfg WeathercamConfig) (*WeathercamClient, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if cfg.StationsURL == "" || cfg.DataURL == "" || cfg.ImageBaseURL == "" {
		return nil, errors.New("Digitraffic weathercam URLs are required")
	}
	for _, raw := range []string{cfg.StationsURL, cfg.DataURL, cfg.ImageBaseURL} {
		if err := validateDigitrafficURL(raw); err != nil {
			return nil, err
		}
	}
	if cfg.SourceName == "" {
		cfg.SourceName = DigitrafficWeathercamSourceName
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 5 * time.Minute
	}
	if cfg.StreamInterval <= 0 {
		cfg.StreamInterval = 30 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 20 * time.Second
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "GoTrafficPlatform/1.0"
	}
	return &WeathercamClient{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: cfg.Timeout},
		status:     Status{Name: cfg.SourceName, Kind: "digitraffic-weathercam", Configured: true, Enabled: true},
	}, nil
}

// FetchFrame retrieves one selected preset image. The station and preset must
// already exist in the latest trusted snapshot, so callers cannot turn this
// endpoint into an arbitrary URL proxy.
func (c *WeathercamClient) FetchFrame(ctx context.Context, stationID, presetID string) ([]byte, time.Time, error) {
	if c == nil {
		return nil, time.Time{}, errors.New("Digitraffic weathercam source is disabled")
	}
	stationID = strings.TrimSpace(stationID)
	presetID = strings.TrimSpace(presetID)
	c.mu.RLock()
	var selected *WeathercamObservation
	for index := range c.snapshot.Cameras {
		item := c.snapshot.Cameras[index]
		if item.StationID == stationID && item.PresetID == presetID {
			selected = &item
			break
		}
	}
	c.mu.RUnlock()
	if selected == nil {
		return nil, time.Time{}, errors.New("weathercam preset is not available in the current snapshot")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, selected.ImageURL, nil)
	if err != nil {
		return nil, time.Time{}, errors.New("create weathercam image request failed")
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, time.Time{}, errors.New("weathercam image request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, time.Time{}, fmt.Errorf("weathercam image returned HTTP %d", resp.StatusCode)
	}
	const maxImageBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, time.Time{}, errors.New("read weathercam image failed")
	}
	if len(body) == 0 || len(body) > maxImageBytes {
		return nil, time.Time{}, errors.New("weathercam image is empty or exceeds 4 MB")
	}
	return body, selected.ObservedAt, nil
}

func (c *WeathercamClient) Config() WeathercamConfig { return c.cfg }

func (c *WeathercamClient) Status() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	status := c.status
	if c.snapshot.ObservedAt != nil && time.Since(*c.snapshot.ObservedAt) > 20*time.Minute {
		status.Healthy = false
		status.LastError = fmt.Sprintf("Digitraffic weathercam data is stale: observed at %s", c.snapshot.ObservedAt.UTC().Format(time.RFC3339))
	}
	return status
}

func (c *WeathercamClient) Snapshot() WeathercamSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := c.snapshot
	out.Cameras = append([]WeathercamObservation(nil), c.snapshot.Cameras...)
	return out
}

func (c *WeathercamClient) Sync(ctx context.Context) (WeathercamSnapshot, error) {
	if c == nil {
		return WeathercamSnapshot{}, errors.New("Digitraffic weathercam source is disabled")
	}
	attempted := time.Now().UTC()
	c.mu.Lock()
	c.status.LastAttemptAt = &attempted
	c.mu.Unlock()
	stations, err := c.fetchStations(ctx)
	if err != nil {
		return c.fail(err)
	}
	data, err := c.fetchData(ctx)
	if err != nil {
		return c.fail(err)
	}
	snapshot := buildWeathercamSnapshot(c.cfg, stations, data)
	if len(snapshot.Cameras) == 0 {
		return c.fail(errors.New("Digitraffic weathercam source returned no collected presets"))
	}
	now := time.Now().UTC()
	c.mu.Lock()
	c.status.Healthy = true
	c.status.LastError = ""
	c.status.LastSuccessAt = &now
	c.status.RecordsObserved = len(snapshot.Cameras)
	c.snapshot = snapshot
	c.mu.Unlock()
	return snapshot, nil
}

func (c *WeathercamClient) fail(err error) (WeathercamSnapshot, error) {
	c.mu.Lock()
	c.status.Healthy = false
	c.status.LastError = err.Error()
	c.mu.Unlock()
	return WeathercamSnapshot{}, err
}

type weathercamFeature struct {
	ID       string `json:"id"`
	Geometry struct {
		Coordinates []float64 `json:"coordinates"`
	} `json:"geometry"`
	Properties struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		CollectionState string `json:"collectionStatus"`
		Presets         []struct {
			ID           string `json:"id"`
			InCollection bool   `json:"inCollection"`
		} `json:"presets"`
	} `json:"properties"`
}

type weathercamStationsResponse struct {
	Features []weathercamFeature `json:"features"`
}

type weathercamDataResponse struct {
	DataUpdatedTime string `json:"dataUpdatedTime"`
	Stations        []struct {
		ID              string `json:"id"`
		DataUpdatedTime string `json:"dataUpdatedTime"`
		Presets         []struct {
			ID           string `json:"id"`
			MeasuredTime string `json:"measuredTime"`
		} `json:"presets"`
	} `json:"stations"`
}

func (c *WeathercamClient) fetchStations(ctx context.Context) ([]weathercamFeature, error) {
	body, err := c.get(ctx, c.cfg.StationsURL)
	if err != nil {
		return nil, err
	}
	var payload weathercamStationsResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, errors.New("decode Digitraffic weathercam stations failed")
	}
	return payload.Features, nil
}

func (c *WeathercamClient) fetchData(ctx context.Context) (weathercamDataResponse, error) {
	body, err := c.get(ctx, c.cfg.DataURL)
	if err != nil {
		return weathercamDataResponse{}, err
	}
	var payload weathercamDataResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return weathercamDataResponse{}, errors.New("decode Digitraffic weathercam data failed")
	}
	return payload, nil
}

func (c *WeathercamClient) get(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("create Digitraffic weathercam request failed")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Digitraffic-User", c.cfg.UserAgent)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, errors.New("Digitraffic weathercam request failed")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil {
		return nil, errors.New("read Digitraffic weathercam response failed")
	}
	if len(body) > 8<<20 {
		return nil, errors.New("Digitraffic weathercam response exceeds 8 MB")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Digitraffic weathercam returned HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func buildWeathercamSnapshot(cfg WeathercamConfig, stations []weathercamFeature, data weathercamDataResponse) WeathercamSnapshot {
	type stationMeta struct {
		name, status string
		lat, lon     float64
		presets      map[string]bool
	}
	metadata := make(map[string]stationMeta, len(stations))
	for _, station := range stations {
		if station.ID == "" {
			station.ID = station.Properties.ID
		}
		if len(station.Geometry.Coordinates) < 2 {
			continue
		}
		meta := stationMeta{name: station.Properties.Name, status: station.Properties.CollectionState, lat: station.Geometry.Coordinates[1], lon: station.Geometry.Coordinates[0], presets: map[string]bool{}}
		for _, preset := range station.Properties.Presets {
			if preset.InCollection {
				meta.presets[preset.ID] = true
			}
		}
		metadata[station.ID] = meta
	}
	out := WeathercamSnapshot{SourceName: cfg.SourceName, Cameras: make([]WeathercamObservation, 0)}
	var newest time.Time
	if parsed, err := time.Parse(time.RFC3339, data.DataUpdatedTime); err == nil {
		value := parsed.UTC()
		out.DataUpdatedTime = &value
	}
	for _, station := range data.Stations {
		meta, ok := metadata[station.ID]
		if !ok || !strings.EqualFold(meta.status, "GATHERING") {
			continue
		}
		for _, preset := range station.Presets {
			if !meta.presets[preset.ID] {
				continue
			}
			observed, err := time.Parse(time.RFC3339, preset.MeasuredTime)
			if err != nil {
				continue
			}
			base := strings.TrimRight(cfg.ImageBaseURL, "/") + "/" + url.PathEscape(preset.ID) + ".jpg"
			item := WeathercamObservation{StationID: station.ID, StationName: meta.name, PresetID: preset.ID, ImageURL: base, ThumbnailURL: base + "?thumbnail=true", Latitude: meta.lat, Longitude: meta.lon, ObservedAt: observed.UTC(), CollectionState: meta.status}
			out.Cameras = append(out.Cameras, item)
			if item.ObservedAt.After(newest) {
				newest = item.ObservedAt
			}
		}
	}
	if !newest.IsZero() {
		value := newest.UTC()
		out.ObservedAt = &value
	}
	return out
}
