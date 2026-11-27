// Package source contains adapters for external traffic data providers.
//
// The data.gov.sg traffic-images endpoint is intentionally modelled as a
// camera metadata source. It does not expose vehicle counts or speeds, so
// this adapter never turns an image into a traffic Event. Consumers can use
// the observations to show camera freshness and coverage while keeping the
// traffic metrics semantics honest.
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

const DataGovSGTrafficImagesURL = "https://api.data.gov.sg/v1/transport/traffic-images"

// CameraObservation is one camera record returned by data.gov.sg. The image
// URL is retained for a client that wants to render the latest frame, while
// latitude/longitude and timestamps are useful for freshness and mapping.
type CameraObservation struct {
	CameraID   string    `json:"cameraId"`
	ImageURL   string    `json:"imageUrl"`
	ObservedAt time.Time `json:"observedAt"`
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	Width      int       `json:"width,omitempty"`
	Height     int       `json:"height,omitempty"`
	MD5        string    `json:"md5,omitempty"`
}

// CameraSnapshot is a successful response from the camera endpoint. It is
// deliberately separate from model.Event: no vehicle_count, avg_speed or
// intersection_id is inferred from imagery.
type CameraSnapshot struct {
	SourceName string              `json:"sourceName"`
	ObservedAt *time.Time          `json:"observedAt,omitempty"`
	Cameras    []CameraObservation `json:"cameras"`
}

// CameraClient fetches the public data.gov.sg traffic-images feed. APIKey is
// optional; when supplied it is sent as X-API-Key, which also makes the
// adapter usable with deployments where the provider requires a key.
type CameraClient struct {
	URL        string
	APIKey     string
	SourceName string
	HTTPClient *http.Client
	mu         sync.RWMutex
	status     Status
	snapshot   CameraSnapshot
}

// NewDataGovSGCameraClient creates a client for the public feed. The URL can
// be overridden in tests or by a proxy. The environment variables are:
// TRAFFIC_CAMERA_SOURCE_URL, TRAFFIC_CAMERA_API_KEY and
// TRAFFIC_CAMERA_SOURCE_NAME.
func NewDataGovSGCameraClient() *CameraClient {
	endpoint := strings.TrimSpace(os.Getenv("TRAFFIC_CAMERA_SOURCE_URL"))
	if endpoint == "" {
		endpoint = DataGovSGTrafficImagesURL
	}
	name := strings.TrimSpace(os.Getenv("TRAFFIC_CAMERA_SOURCE_NAME"))
	if name == "" {
		name = "data-gov-sg-camera"
	}
	return &CameraClient{
		URL:        endpoint,
		APIKey:     strings.TrimSpace(os.Getenv("TRAFFIC_CAMERA_API_KEY")),
		SourceName: name,
		HTTPClient: &http.Client{Timeout: parseDurationEnv("TRAFFIC_CAMERA_SOURCE_TIMEOUT", 10*time.Second)},
	}
}

// Sync fetches one observation and stores it in memory for API clients. A
// failed request retains the last good snapshot and marks the source
// unhealthy, so stale data is never silently presented as a fresh fetch.
func (c *CameraClient) Sync(ctx context.Context) (CameraSnapshot, error) {
	if c == nil {
		return CameraSnapshot{}, errors.New("camera source client is nil")
	}
	attempted := time.Now().UTC()
	c.mu.Lock()
	c.status = c.baseStatusLocked()
	c.status.LastAttemptAt = &attempted
	c.mu.Unlock()
	snapshot, err := c.Fetch(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.status.Healthy = false
		c.status.LastError = err.Error()
		return CameraSnapshot{}, err
	}
	succeeded := time.Now().UTC()
	c.status.Healthy = true
	c.status.LastError = ""
	c.status.LastSuccessAt = &succeeded
	c.status.RecordsObserved = len(snapshot.Cameras)
	c.snapshot = cloneCameraSnapshot(snapshot)
	return snapshot, nil
}

// Status returns source health without exposing the URL or API key.
func (c *CameraClient) Status() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	status := c.baseStatusLocked()
	if status.LastAttemptAt != nil {
		value := *status.LastAttemptAt
		status.LastAttemptAt = &value
	}
	if status.LastSuccessAt != nil {
		value := *status.LastSuccessAt
		status.LastSuccessAt = &value
	}
	return status
}

// Snapshot returns a copy of the latest successfully fetched camera list.
// Camera metadata is ephemeral and will be fetched again after restart.
func (c *CameraClient) Snapshot() CameraSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snapshot := cloneCameraSnapshot(c.snapshot)
	if snapshot.SourceName == "" {
		snapshot.SourceName = valueOr(c.SourceName, "data-gov-sg-camera")
	}
	if snapshot.Cameras == nil {
		snapshot.Cameras = []CameraObservation{}
	}
	return snapshot
}

func (c *CameraClient) baseStatusLocked() Status {
	status := c.status
	status.Name = valueOr(c.SourceName, "data-gov-sg-camera")
	status.Kind = "camera-metadata"
	status.Configured = strings.TrimSpace(c.URL) != ""
	status.Enabled = true
	return status
}

func cloneCameraSnapshot(snapshot CameraSnapshot) CameraSnapshot {
	copy := snapshot
	copy.Cameras = append([]CameraObservation(nil), snapshot.Cameras...)
	if snapshot.ObservedAt != nil {
		value := *snapshot.ObservedAt
		copy.ObservedAt = &value
	}
	return copy
}

// Fetch retrieves and validates a camera snapshot. A non-success HTTP status,
// malformed JSON, or an invalid timestamp is returned as an error. Empty
// camera lists are valid because the provider can return an empty interval.
func (c *CameraClient) Fetch(ctx context.Context) (CameraSnapshot, error) {
	if c == nil {
		return CameraSnapshot{}, errors.New("camera source client is nil")
	}
	endpoint := strings.TrimSpace(c.URL)
	if endpoint == "" {
		return CameraSnapshot{}, errors.New("camera source URL is empty")
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return CameraSnapshot{}, fmt.Errorf("create camera request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("X-API-Key", key)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return CameraSnapshot{}, fmt.Errorf("fetch camera source: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return CameraSnapshot{}, fmt.Errorf("camera source returned %s", resp.Status)
	}
	var payload trafficImagesResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&payload); err != nil {
		return CameraSnapshot{}, fmt.Errorf("decode camera source: %w", err)
	}
	return c.parse(payload)
}

func (c *CameraClient) parse(payload trafficImagesResponse) (CameraSnapshot, error) {
	if payload.Items == nil {
		return CameraSnapshot{}, errors.New("camera source response must contain an items array")
	}
	name := strings.TrimSpace(c.SourceName)
	if name == "" {
		name = "data-gov-sg-camera"
	}
	snapshot := CameraSnapshot{SourceName: name, Cameras: make([]CameraObservation, 0)}
	var newest *time.Time
	for itemIndex, item := range payload.Items {
		itemTime, err := parseTimestamp(item.Timestamp)
		if err != nil {
			return CameraSnapshot{}, fmt.Errorf("camera item %d timestamp: %w", itemIndex, err)
		}
		for cameraIndex, camera := range item.Cameras {
			cameraTime := itemTime
			if strings.TrimSpace(camera.Timestamp) != "" {
				cameraTime, err = parseTimestamp(camera.Timestamp)
				if err != nil {
					return CameraSnapshot{}, fmt.Errorf("camera item %d camera %d timestamp: %w", itemIndex, cameraIndex, err)
				}
			}
			cameraID := strings.TrimSpace(camera.CameraID)
			if cameraID == "" {
				return CameraSnapshot{}, fmt.Errorf("camera item %d camera %d has no camera_id", itemIndex, cameraIndex)
			}
			imageURL, imageErr := url.ParseRequestURI(strings.TrimSpace(camera.Image))
			if imageErr != nil || imageURL.Host == "" || (imageURL.Scheme != "https" && imageURL.Scheme != "http") {
				return CameraSnapshot{}, fmt.Errorf("camera %s has no valid HTTP image URL", cameraID)
			}
			if camera.Location.Latitude < -90 || camera.Location.Latitude > 90 || camera.Location.Longitude < -180 || camera.Location.Longitude > 180 {
				return CameraSnapshot{}, fmt.Errorf("camera %s has invalid coordinates", cameraID)
			}
			observation := CameraObservation{
				CameraID:   cameraID,
				ImageURL:   strings.TrimSpace(camera.Image),
				ObservedAt: cameraTime,
				Latitude:   camera.Location.Latitude,
				Longitude:  camera.Location.Longitude,
				Width:      camera.Metadata.Width,
				Height:     camera.Metadata.Height,
				MD5:        strings.TrimSpace(camera.Metadata.MD5),
			}
			snapshot.Cameras = append(snapshot.Cameras, observation)
			if newest == nil || cameraTime.After(*newest) {
				value := cameraTime
				newest = &value
			}
		}
	}
	if newest != nil {
		snapshot.ObservedAt = newest
	}
	return snapshot, nil
}

func parseTimestamp(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New("timestamp is empty")
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid RFC3339 timestamp %q", value)
	}
	return parsed.UTC(), nil
}

type trafficImagesResponse struct {
	Items []trafficImageItem `json:"items"`
}

type trafficImageItem struct {
	Timestamp string          `json:"timestamp"`
	Cameras   []trafficCamera `json:"cameras"`
}

type trafficCamera struct {
	Timestamp string          `json:"timestamp"`
	Image     string          `json:"image"`
	CameraID  string          `json:"camera_id"`
	Location  cameraLocation  `json:"location"`
	Metadata  cameraImageMeta `json:"image_metadata"`
}

type cameraLocation struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type cameraImageMeta struct {
	Height int    `json:"height"`
	Width  int    `json:"width"`
	MD5    string `json:"md5"`
}
