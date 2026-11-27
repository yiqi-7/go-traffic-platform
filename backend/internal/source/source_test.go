package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSyncParsesNormalizedEventsAndAPIKey(t *testing.T) {
	var gotKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"events":[{"eventId":"e-1","intersectionId":"A-101","timestamp":"2026-11-27T08:30:00+08:00","vehicleCount":42,"avgSpeed":18.6}]}`))
	}))
	defer server.Close()
	c, err := New(Config{Enabled: true, Kind: "normalized-events", URL: server.URL, Method: http.MethodGet, APIKey: "secret", APIKeyHeader: "Authorization", Timeout: time.Second, Name: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	events, err := c.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "secret" {
		t.Fatalf("API key header = %q", gotKey)
	}
	if len(events) != 1 || events[0].ID != "e-1" || events[0].VehicleCount != 42 || events[0].Source != "fixture" {
		t.Fatalf("unexpected events: %+v", events)
	}
	status := c.Status()
	if !status.Healthy || status.RecordsObserved != 1 || status.LastSuccessAt == nil {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestSyncSupportsSnakeCaseAndDataEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"events":[{"intersection_id":"A-204","eventTime":"2026-11-27T00:00:00Z","vehicle_count":3,"avg_speed":9.5}]}}`))
	}))
	defer server.Close()
	c, err := New(Config{Enabled: true, Kind: "normalized-events", URL: server.URL, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	events, err := c.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].IntersectionID != "A-204" || events[0].VehicleCount != 3 || events[0].ID == "" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestSyncRecordsHTTPFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}))
	defer server.Close()
	c, err := New(Config{Enabled: true, Kind: "normalized-events", URL: server.URL, Timeout: time.Second, Name: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("expected HTTP error, got %v", err)
	}
	status := c.Status()
	if status.Healthy || !strings.Contains(status.LastError, "502") || status.LastAttemptAt == nil {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestNewRejectsUnsafeURLAndSimulator(t *testing.T) {
	for _, cfg := range []Config{
		{Enabled: true, Kind: "normalized-events", URL: "https://user:pass@example.com/events"},
		{Enabled: true, Kind: "normalized-events", URL: "file:///tmp/events"},
		{Enabled: true, Kind: "normalized-events", URL: "https://example.com/events#token"},
		{Enabled: true, Kind: "normalized-events", URL: "https://example.com/events", Name: "simulator"},
	} {
		if _, err := New(cfg); err == nil {
			t.Fatalf("expected config rejection for %+v", cfg)
		}
	}
}

func TestSyncRejectsFutureAndSimulatorEvents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"events":[{"intersectionId":"A-101","timestamp":"2099-01-01T00:00:00Z","vehicleCount":1,"avgSpeed":2}]}`))
	}))
	c, err := New(Config{Enabled: true, Kind: "normalized-events", URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "future") {
		t.Fatalf("future timestamp accepted: %v", err)
	}
	server.Close()
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"events":[{"intersectionId":"A-101","timestamp":"2026-11-27T00:00:00Z","vehicleCount":1,"avgSpeed":2,"source":"simulator"}]}`))
	}))
	defer server.Close()
	c, err = New(Config{Enabled: true, Kind: "normalized-events", URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "simulator") {
		t.Fatalf("simulator source accepted: %v", err)
	}
}

func TestSyncRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(strings.Repeat("x", 4<<20+1)))
	}))
	defer server.Close()
	c, err := New(Config{Enabled: true, Kind: "normalized-events", URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "4 MB") {
		t.Fatalf("oversized response accepted: %v", err)
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("TRAFFIC_SOURCE_ENABLED", "true")
	t.Setenv("TRAFFIC_SOURCE_KIND", "normalized-events")
	t.Setenv("TRAFFIC_SOURCE_URL", "https://example.invalid/events")
	t.Setenv("TRAFFIC_SOURCE_API_KEY_HEADER", "Authorization")
	t.Setenv("TRAFFIC_SOURCE_TIMEOUT", "2s")
	cfg := ConfigFromEnv()
	if !cfg.Enabled || cfg.Timeout != 2*time.Second || cfg.APIKeyHeader != "Authorization" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}
