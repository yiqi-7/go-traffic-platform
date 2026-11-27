package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCameraClientFetchParsesMetadataWithoutTrafficMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			t.Fatalf("API key header = %q", r.Header.Get("X-API-Key"))
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Fatalf("Accept header = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"timestamp":"2026-11-27T14:46:14+08:00","cameras":[{"timestamp":"2026-11-27T14:46:14+08:00","image":"https://images.data.gov.sg/a.jpg","location":{"latitude":1.447,"longitude":103.771},"camera_id":"2701","image_metadata":{"height":480,"width":640,"md5":"abc"}}]}]}`))
	}))
	defer server.Close()

	client := &CameraClient{URL: server.URL, APIKey: "test-key", SourceName: "data-gov-sg-camera", HTTPClient: server.Client()}
	snapshot, err := client.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	if snapshot.SourceName != "data-gov-sg-camera" || len(snapshot.Cameras) != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	camera := snapshot.Cameras[0]
	if camera.CameraID != "2701" || camera.ImageURL == "" || camera.Latitude != 1.447 || camera.Width != 640 || camera.Height != 480 || camera.MD5 != "abc" {
		t.Fatalf("camera = %+v", camera)
	}
	if snapshot.ObservedAt == nil || snapshot.ObservedAt.Format(time.RFC3339) != "2026-11-27T06:46:14Z" {
		t.Fatalf("ObservedAt = %v", snapshot.ObservedAt)
	}
}

func TestCameraClientFetchRejectsBadResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "missing authentication token", http.StatusForbidden)
	}))
	defer server.Close()
	client := &CameraClient{URL: server.URL, HTTPClient: server.Client()}
	_, err := client.Fetch(context.Background())
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("Fetch() error = %v", err)
	}
}

func TestCameraClientSyncTracksFailureAndRetainsLastGoodSnapshot(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests > 1 {
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"timestamp":"2026-11-27T14:46:14+08:00","cameras":[{"image":"https://example.test/a.jpg","camera_id":"2701"}]}]}`))
	}))
	defer server.Close()
	client := &CameraClient{URL: server.URL, HTTPClient: server.Client()}
	if _, err := client.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	status := client.Status()
	if !status.Healthy || !status.Configured || !status.Enabled || status.Kind != "camera-metadata" || status.RecordsObserved != 1 || status.LastSuccessAt == nil || status.LastAttemptAt == nil {
		t.Fatalf("status = %+v", status)
	}
	if _, err := client.Sync(context.Background()); err == nil {
		t.Fatal("failed sync should return error")
	}
	status = client.Status()
	if status.Healthy || status.LastError == "" || status.LastSuccessAt == nil || status.RecordsObserved != 1 {
		t.Fatalf("failed status = %+v", status)
	}
	snapshot := client.Snapshot()
	if len(snapshot.Cameras) != 1 || snapshot.Cameras[0].CameraID != "2701" {
		t.Fatalf("last good snapshot = %+v", snapshot)
	}
	snapshot.Cameras[0].CameraID = "mutated"
	if client.Snapshot().Cameras[0].CameraID != "2701" {
		t.Fatal("Snapshot must return a copy")
	}
}

func TestCameraClientFetchRespectsCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client := &CameraClient{URL: server.URL, HTTPClient: &http.Client{Timeout: 20 * time.Millisecond}}
	if _, err := client.Sync(context.Background()); err == nil {
		t.Fatal("Fetch should fail when the upstream exceeds timeout")
	}
	if client.Status().Healthy || client.Status().LastError == "" {
		t.Fatalf("status = %+v", client.Status())
	}
}

func TestCameraClientFetchRejectsUnrecognizedPayload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"message":"maintenance"}`))
	}))
	defer server.Close()
	client := &CameraClient{URL: server.URL, HTTPClient: server.Client()}
	if _, err := client.Fetch(context.Background()); err == nil {
		t.Fatal("a missing items field must not be treated as a healthy empty camera list")
	}
}

func TestCameraClientFetchRejectsInvalidCameraTimestamp(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"timestamp":"2026-11-27T14:46:14+08:00","cameras":[{"timestamp":"bad","image":"https://example.test/a.jpg","camera_id":"2701"}]}]}`))
	}))
	defer server.Close()
	client := &CameraClient{URL: server.URL, HTTPClient: server.Client()}
	_, err := client.Fetch(context.Background())
	if err == nil || !strings.Contains(err.Error(), "invalid RFC3339") {
		t.Fatalf("Fetch() error = %v", err)
	}
}

func TestCameraClientFetchAllowsEmptyItems(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	client := &CameraClient{URL: server.URL, HTTPClient: server.Client()}
	snapshot, err := client.Fetch(context.Background())
	if err != nil || len(snapshot.Cameras) != 0 || snapshot.ObservedAt != nil {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
}

func TestNewDataGovSGCameraClientUsesEnvironment(t *testing.T) {
	t.Setenv("TRAFFIC_CAMERA_SOURCE_URL", "https://proxy.example.test/cameras")
	t.Setenv("TRAFFIC_CAMERA_API_KEY", "secret")
	t.Setenv("TRAFFIC_CAMERA_SOURCE_NAME", "sg-cameras")
	client := NewDataGovSGCameraClient()
	if client.URL != "https://proxy.example.test/cameras" || client.APIKey != "secret" || client.SourceName != "sg-cameras" {
		t.Fatalf("client = %+v", client)
	}
}
