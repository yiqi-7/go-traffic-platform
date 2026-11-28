package source

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWeathercamFetchFrameUsesCurrentSnapshotAndReturnsJPEG(t *testing.T) {
	observed := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/C0150301.jpg" {
			t.Fatalf("unexpected image path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("jpeg-frame"))
	}))
	defer server.Close()
	client := &WeathercamClient{
		cfg:        WeathercamConfig{UserAgent: "test-agent"},
		httpClient: server.Client(),
		snapshot: WeathercamSnapshot{Cameras: []WeathercamObservation{{
			StationID: "C01503", PresetID: "C0150301", ImageURL: server.URL + "/C0150301.jpg", ObservedAt: observed,
		}}},
	}
	body, gotObserved, err := client.FetchFrame(context.Background(), "C01503", "C0150301")
	if err != nil {
		t.Fatalf("FetchFrame() error = %v", err)
	}
	if string(body) != "jpeg-frame" || !gotObserved.Equal(observed) {
		t.Fatalf("frame = %q observed=%v", body, gotObserved)
	}
}

func TestWeathercamFetchFrameRejectsPresetOutsideCurrentSnapshot(t *testing.T) {
	client := &WeathercamClient{snapshot: WeathercamSnapshot{Cameras: []WeathercamObservation{{StationID: "C01503", PresetID: "C0150301"}}}}
	if _, _, err := client.FetchFrame(context.Background(), "C01503", "C0150302"); err == nil {
		t.Fatal("FetchFrame() should reject an unavailable preset")
	}
}

func TestBuildWeathercamSnapshotIncludesOfficialRegionMetadata(t *testing.T) {
	when := time.Date(2026, 11, 28, 5, 45, 0, 0, time.UTC)
	station := weathercamFeature{ID: "C01503"}
	station.Geometry.Coordinates = []float64{23.99616, 60.05374}
	station.Properties.ID = "C01503"
	station.Properties.Name = "kt51_Inkoo"
	station.Properties.CollectionState = "GATHERING"
	station.Properties.DataUpdatedTime = when.Format(time.RFC3339)
	station.Properties.Province = "Uusimaa"
	station.Properties.ProvinceCode = 1
	station.Properties.Municipality = "Inkoo"
	station.Properties.Presets = []struct {
		ID           string `json:"id"`
		InCollection bool   `json:"inCollection"`
	}{{ID: "C0150301", InCollection: true}}
	dataBody := `{"stations":[{"id":"C01503","presets":[{"id":"C0150301","measuredTime":"` + when.Format(time.RFC3339) + `"}]}]}`
	var data weathercamDataResponse
	if err := json.Unmarshal([]byte(dataBody), &data); err != nil {
		t.Fatal(err)
	}
	snapshot := buildWeathercamSnapshot(WeathercamConfig{SourceName: DigitrafficWeathercamSourceName, ImageBaseURL: "https://weathercam.digitraffic.fi"}, []weathercamFeature{station}, data)
	if len(snapshot.Cameras) != 1 {
		t.Fatalf("camera count = %d, want 1", len(snapshot.Cameras))
	}
	camera := snapshot.Cameras[0]
	if camera.Region != "Uusimaa" || camera.RegionCode != 1 || camera.Municipality != "Inkoo" {
		t.Fatalf("region metadata = %+v", camera)
	}
}
