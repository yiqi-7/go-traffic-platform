package source

import (
	"context"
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
