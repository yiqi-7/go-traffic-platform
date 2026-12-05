package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"traffic-platform/internal/model"
)

// Config describes a normalized external traffic event source. The source is
// deliberately separate from camera metadata sources: it only accepts events
// that already contain vehicle and speed measurements.
type Config struct {
	Enabled      bool
	Kind         string
	URL          string
	Method       string
	APIKey       string
	APIKeyHeader string
	Interval     time.Duration
	Timeout      time.Duration
	Name         string
}

// ConfigFromEnv reads TRAFFIC_SOURCE_* settings. An enabled source without a
// URL is treated as a configuration error by New.
func ConfigFromEnv() Config {
	timeout := parseDurationEnv("TRAFFIC_SOURCE_TIMEOUT", 10*time.Second)
	interval := parseDurationEnv("TRAFFIC_SOURCE_INTERVAL", time.Minute)
	method := strings.ToUpper(strings.TrimSpace(os.Getenv("TRAFFIC_SOURCE_METHOD")))
	if method == "" {
		method = http.MethodGet
	}
	name := strings.TrimSpace(os.Getenv("TRAFFIC_SOURCE_NAME"))
	if name == "" {
		name = strings.TrimSpace(os.Getenv("TRAFFIC_SOURCE_KIND"))
	}
	if name == "" {
		name = "external-normalized-events"
	}
	return Config{
		Enabled:      isTrue(os.Getenv("TRAFFIC_SOURCE_ENABLED")),
		Kind:         strings.TrimSpace(os.Getenv("TRAFFIC_SOURCE_KIND")),
		URL:          strings.TrimSpace(os.Getenv("TRAFFIC_SOURCE_URL")),
		Method:       method,
		APIKey:       strings.TrimSpace(os.Getenv("TRAFFIC_SOURCE_API_KEY")),
		APIKeyHeader: valueOr(os.Getenv("TRAFFIC_SOURCE_API_KEY_HEADER"), "X-API-Key"),
		Interval:     interval,
		Timeout:      timeout,
		Name:         name,
	}
}

// Status exposes source health without exposing credentials.
type Status struct {
	Name              string                     `json:"name"`
	Kind              string                     `json:"kind"`
	Configured        bool                       `json:"configured"`
	Enabled           bool                       `json:"enabled"`
	Healthy           bool                       `json:"healthy"`
	SyncState         string                     `json:"syncState,omitempty"`
	StationsTotal     int                        `json:"stationsTotal"`
	StationsAvailable int                        `json:"stationsAvailable"`
	StationFailures   []model.StationSyncFailure `json:"stationFailures,omitempty"`
	LastSuccessAt     *time.Time                 `json:"lastSuccessAt,omitempty"`
	LastError         string                     `json:"lastError,omitempty"`
	RecordsObserved   int                        `json:"recordsObserved"`
	RecordsInserted   int                        `json:"recordsInserted"`
	RecordsDuplicate  int                        `json:"recordsDuplicate"`
	RecordsRejected   int                        `json:"recordsRejected"`
	LastAttemptAt     *time.Time                 `json:"lastAttemptAt,omitempty"`
}

// Client polls one normalized event source. Call Sync periodically from the
// application scheduler and add returned events through Store.AddEvent.
type Client struct {
	cfg        Config
	httpClient *http.Client
	mu         sync.RWMutex
	status     Status
}

func New(cfg Config) (*Client, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return nil, errors.New("traffic source URL is required")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
		return nil, errors.New("traffic source URL must be an absolute HTTP or HTTPS URL without user credentials or a fragment")
	}
	if cfg.Kind == "" {
		cfg.Kind = "normalized-events"
	}
	if cfg.Kind != "normalized-events" {
		return nil, fmt.Errorf("unsupported traffic source kind %q", cfg.Kind)
	}
	if cfg.Method == "" {
		cfg.Method = http.MethodGet
	}
	if cfg.Name == "" {
		cfg.Name = "external-normalized-events"
	}
	if strings.EqualFold(strings.TrimSpace(cfg.Name), "simulator") {
		return nil, errors.New("traffic source name cannot be simulator")
	}
	if cfg.APIKeyHeader == "" {
		cfg.APIKeyHeader = "X-API-Key"
	}
	if cfg.Method != http.MethodGet && cfg.Method != http.MethodPost {
		return nil, fmt.Errorf("unsupported traffic source method %q", cfg.Method)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.Interval <= 0 {
		cfg.Interval = time.Minute
	}
	c := &Client{
		cfg: cfg,
		httpClient: &http.Client{Timeout: cfg.Timeout, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			// Never forward a source credential to a redirect destination.
			return http.ErrUseLastResponse
		}},
		status: Status{Name: cfg.Name, Kind: cfg.Kind, Configured: true, Enabled: true},
	}
	return c, nil
}

func (c *Client) Config() Config { return c.cfg }
func (c *Client) Status() Status { c.mu.RLock(); defer c.mu.RUnlock(); return c.status }

// RecordSyncResult records what the application accepted after a successful
// fetch. The source adapter cannot know whether an event maps to a configured
// intersection or is an idempotent duplicate, so the scheduler reports those
// outcomes here.
func (c *Client) RecordSyncResult(inserted, duplicate, rejected int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.status.RecordsInserted += maxNonNegative(inserted)
	c.status.RecordsDuplicate += maxNonNegative(duplicate)
	c.status.RecordsRejected += maxNonNegative(rejected)
	if rejected > 0 {
		c.status.Healthy = false
		c.status.LastError = fmt.Sprintf("%d traffic events rejected: intersection mapping is missing", rejected)
	}
	c.mu.Unlock()
}

// Sync retrieves and validates one source response. It updates health status
// for both successful and failed requests; callers decide how to persist events.
func (c *Client) Sync(ctx context.Context) ([]model.Event, error) {
	if c == nil {
		return nil, errors.New("traffic source is disabled")
	}
	attempted := time.Now().UTC()
	c.mu.Lock()
	c.status.LastAttemptAt = &attempted
	c.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, c.cfg.Method, c.cfg.URL, nil)
	if err != nil {
		return c.fail(errors.New("traffic source request could not be created"))
	}
	if c.cfg.APIKey != "" {
		req.Header.Set(c.cfg.APIKeyHeader, c.cfg.APIKey)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		// net/http errors include the requested URL. Do not expose a query
		// token or a credential-bearing request in the public health response.
		var netErr net.Error
		if errors.Is(err, context.Canceled) {
			return c.fail(errors.New("traffic source request was canceled"))
		}
		if errors.As(err, &netErr) && netErr.Timeout() {
			return c.fail(errors.New("traffic source request timed out"))
		}
		return c.fail(errors.New("traffic source request failed"))
	}
	defer resp.Body.Close()
	const maxResponseBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return c.fail(errors.New("traffic source response could not be read"))
	}
	if len(body) > maxResponseBytes {
		return c.fail(errors.New("traffic source response exceeds 4 MB"))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Upstream error bodies may echo authentication headers or URLs.
		return c.fail(fmt.Errorf("traffic source returned HTTP %d", resp.StatusCode))
	}
	events, err := decodeEvents(body, c.cfg.Name)
	if err != nil {
		return c.fail(err)
	}
	now := time.Now().UTC()
	c.mu.Lock()
	c.status.Healthy = true
	c.status.LastError = ""
	c.status.LastSuccessAt = &now
	c.status.RecordsObserved = len(events)
	c.mu.Unlock()
	return events, nil
}

func (c *Client) fail(err error) ([]model.Event, error) {
	c.mu.Lock()
	c.status.Healthy = false
	c.status.LastError = err.Error()
	c.mu.Unlock()
	return nil, err
}

type responseEnvelope struct {
	Events []wireEvent `json:"events"`
}
type dataEnvelope struct {
	Events []wireEvent `json:"events"`
}
type wireEvent struct {
	ID                string   `json:"eventId"`
	IDAlt             string   `json:"id"`
	IntersectionID    string   `json:"intersectionId"`
	IntersectionIDAlt string   `json:"intersection_id"`
	Timestamp         string   `json:"timestamp"`
	TimestampAlt      string   `json:"eventTime"`
	VehicleCount      *int     `json:"vehicleCount"`
	VehicleCountAlt   *int     `json:"vehicle_count"`
	AvgSpeed          *float64 `json:"avgSpeed"`
	AvgSpeedAlt       *float64 `json:"avg_speed"`
	Source            string   `json:"source"`
}

func decodeEvents(body []byte, defaultSource string) ([]model.Event, error) {
	var raw json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode traffic source response: %w", err)
	}
	var wires []wireEvent
	switch len(raw) > 0 && raw[0] == '[' {
	case true:
		if err := json.Unmarshal(raw, &wires); err != nil {
			return nil, fmt.Errorf("decode traffic events: %w", err)
		}
	default:
		var envelope responseEnvelope
		if err := json.Unmarshal(raw, &envelope); err == nil && envelope.Events != nil {
			wires = envelope.Events
		} else {
			var wrapped struct {
				Data dataEnvelope `json:"data"`
			}
			if err := json.Unmarshal(raw, &wrapped); err != nil || wrapped.Data.Events == nil {
				return nil, errors.New("traffic source response must contain an events array")
			}
			wires = wrapped.Data.Events
		}
	}
	events := make([]model.Event, 0, len(wires))
	for i, w := range wires {
		id := strings.TrimSpace(w.ID)
		if id == "" {
			id = strings.TrimSpace(w.IDAlt)
		}
		intersection := strings.TrimSpace(w.IntersectionID)
		if intersection == "" {
			intersection = strings.TrimSpace(w.IntersectionIDAlt)
		}
		timestamp := strings.TrimSpace(w.Timestamp)
		if timestamp == "" {
			timestamp = strings.TrimSpace(w.TimestampAlt)
		}
		if intersection == "" || timestamp == "" {
			return nil, fmt.Errorf("event %d is missing intersectionId or timestamp", i)
		}
		t, err := time.Parse(time.RFC3339, timestamp)
		if err != nil {
			return nil, fmt.Errorf("event %d timestamp must be RFC3339", i)
		}
		if t.After(time.Now().UTC().Add(5 * time.Minute)) {
			return nil, fmt.Errorf("event %d timestamp cannot be more than 5 minutes in the future", i)
		}
		vc := w.VehicleCount
		if vc == nil {
			vc = w.VehicleCountAlt
		}
		if vc == nil || *vc < 0 {
			return nil, fmt.Errorf("event %d vehicleCount must be a non-negative number", i)
		}
		sp := w.AvgSpeed
		if sp == nil {
			sp = w.AvgSpeedAlt
		}
		if sp == nil || *sp < 0 {
			return nil, fmt.Errorf("event %d avgSpeed must be a non-negative number", i)
		}
		sourceName := strings.TrimSpace(w.Source)
		if sourceName == "" {
			sourceName = defaultSource
		}
		if strings.EqualFold(sourceName, "simulator") {
			return nil, fmt.Errorf("event %d source cannot be simulator", i)
		}
		if id == "" {
			id = generatedID(intersection, t, *vc, *sp, sourceName)
		}
		events = append(events, model.Event{ID: id, IntersectionID: intersection, EventTime: t, VehicleCount: *vc, AvgSpeed: *sp, Source: sourceName})
	}
	return events, nil
}

func generatedID(intersection string, timestamp time.Time, count int, speed float64, source string) string {
	payload := intersection + "|" + timestamp.UTC().Format(time.RFC3339Nano) + "|" + strconv.Itoa(count) + "|" + strconv.FormatFloat(speed, 'g', -1, 64) + "|" + source
	sum := sha256.Sum256([]byte(payload))
	return "external-" + hex.EncodeToString(sum[:8])
}

func parseDurationEnv(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}
func valueOr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}
func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func maxNonNegative(v int) int {
	if v < 0 {
		return 0
	}
	return v
}
