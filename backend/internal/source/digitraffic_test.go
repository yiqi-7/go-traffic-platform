package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func digitrafficFixture(t *testing.T, mutate func(*digitrafficDataResponse)) (*DigitrafficClient, func()) {
	t.Helper()
	start := time.Now().UTC().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	metadata := digitrafficFeature{ID: 23014}
	metadata.Geometry.Coordinates = []float64{26.302983, 60.699375}
	metadata.Properties.ID = 23014
	metadata.Properties.TMSNumber = 14
	metadata.Properties.Name = "vt6_Lapinjärvi_Kimonkylä"
	metadata.Properties.Municipality = "Lapinjärvi"
	metadata.Properties.CollectionStatus = "GATHERING"
	metadata.Properties.Direction1Municipality = "Kouvola"
	metadata.Properties.Direction2Municipality = "Porvoo"
	metadata.Properties.Sensors = []int{5016, 5019, 5022, 5025}
	data := digitrafficDataResponse{ID: 23014, DataUpdatedTime: time.Now().UTC().Format(time.RFC3339)}
	for _, item := range []struct {
		id    int
		unit  string
		value float64
	}{{5016, "kpl/h", 120}, {5019, "kpl/h", 72}, {5022, "km/h", 87}, {5025, "km/h", 95}} {
		data.SensorValues = append(data.SensorValues, digitrafficSensorValue{ID: item.id, StationID: 23014, Unit: item.unit, Value: item.value, TimeWindowStart: start.Format(time.RFC3339), TimeWindowEnd: start.Add(5 * time.Minute).Format(time.RFC3339), MeasuredTime: time.Now().UTC().Format(time.RFC3339)})
	}
	if mutate != nil {
		mutate(&data)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() == "" || r.Header.Get("Digitraffic-User") == "" {
			t.Error("missing Digitraffic identification headers")
		}
		switch r.URL.Path {
		case "/stations/23014":
			_ = json.NewEncoder(w).Encode(metadata)
		case "/stations/23014/data":
			_ = json.NewEncoder(w).Encode(data)
		default:
			http.NotFound(w, r)
		}
	}))
	client, err := NewDigitrafficClient(DigitrafficConfig{Enabled: true, StationsURL: server.URL + "/stations", DataURL: server.URL + "/stations", StationIDs: []int{23014}, Timeout: time.Second})
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	return client, server.Close
}

func TestDigitrafficSyncPreservesUnitsDirectionsAndStableWindowIDs(t *testing.T) {
	client, closeServer := digitrafficFixture(t, nil)
	defer closeServer()
	snapshot, err := client.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Stations) != 1 || len(snapshot.Events) != 2 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	station := snapshot.Stations[0]
	if station.TMSNumber != 14 {
		t.Fatalf("TMS number missing: %+v", station)
	}
	if station.Latitude != 60.699375 || station.Longitude != 26.302983 || station.Direction1 != "Kouvola" {
		t.Fatalf("incorrect geometry or direction: %+v", station)
	}
	first := snapshot.Events[0]
	if first.Event.VehicleCount != 10 || first.Event.AvgSpeed != 87 || first.FlowRateKplH != 120 || !first.CountEstimated || first.Direction != 1 {
		t.Fatalf("rate must be divided by 12 and retain measurement: %+v", first)
	}
	if snapshot.Events[1].Event.VehicleCount != 6 || snapshot.Events[1].Event.AvgSpeed != 95 {
		t.Fatalf("direction two is incorrect: %+v", snapshot.Events[1])
	}
	if first.Event.EventTime != first.WindowStart || first.WindowEnd.Sub(first.WindowStart) != 5*time.Minute || first.Event.IntersectionID != "digitraffic-lapinjarvi:23014:1" {
		t.Fatalf("incorrect window mapping: %+v", first)
	}
	again, err := client.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again.Events[0].Event.ID != first.Event.ID {
		t.Fatal("the same fixed window must have a stable ID")
	}
	if !client.Status().Healthy || client.Status().RecordsObserved != 2 {
		t.Fatalf("bad source status: %+v", client.Status())
	}
}

func TestDigitrafficStaleStatusRetainsSnapshotAndRecordsResults(t *testing.T) {
	client, closeServer := digitrafficFixture(t, nil)
	defer closeServer()
	if _, err := client.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	client.RecordSyncResult(1, 2, 3)
	client.mu.Lock()
	client.snapshot.Events[0].WindowEnd = time.Now().UTC().Add(-11 * time.Minute)
	client.mu.Unlock()
	status := client.Status()
	if status.Healthy || !strings.Contains(status.LastError, "stale") || status.RecordsInserted != 1 || status.RecordsDuplicate != 2 || status.RecordsRejected != 3 {
		t.Fatalf("unexpected status: %+v", status)
	}
	if len(client.Snapshot().Events) != 2 {
		t.Fatal("last snapshot must be retained")
	}
}

func TestDigitrafficRejectsNonGatheringMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":23014,"geometry":{"coordinates":[26.3,60.7]},"properties":{"id":23014,"tmsNumber":14,"collectionStatus":"MAINTENANCE","sensors":[5016,5019,5022,5025]}}`))
	}))
	defer server.Close()
	client, err := NewDigitrafficClient(DigitrafficConfig{Enabled: true, StationsURL: server.URL, DataURL: server.URL, StationIDs: []int{23014}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "not gathering") {
		t.Fatalf("non-gathering station accepted: %v", err)
	}
}

func TestDigitrafficRejectsIncompleteSlidingMismatchedAndStaleMeasurements(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*digitrafficDataResponse)
	}{
		{"missing speed", func(d *digitrafficDataResponse) { d.SensorValues = d.SensorValues[:3] }},
		{"sliding window", func(d *digitrafficDataResponse) {
			d.SensorValues[0].TimeWindowStart = ""
			d.SensorValues[0].TimeWindowEnd = ""
		}},
		{"wrong unit", func(d *digitrafficDataResponse) { d.SensorValues[0].Unit = "vehicles" }},
		{"mismatched window", func(d *digitrafficDataResponse) {
			d.SensorValues[2].TimeWindowStart = time.Now().UTC().Add(-20 * time.Minute).Format(time.RFC3339)
		}},
		{"wrong station", func(d *digitrafficDataResponse) { d.SensorValues[2].StationID = 23015 }},
		{"negative value", func(d *digitrafficDataResponse) { d.SensorValues[0].Value = -1 }},
		{"stale measurements fresh response", func(d *digitrafficDataResponse) {
			start := time.Now().UTC().Add(-30 * time.Minute).Truncate(5 * time.Minute)
			for i := range d.SensorValues {
				d.SensorValues[i].TimeWindowStart = start.Format(time.RFC3339)
				d.SensorValues[i].TimeWindowEnd = start.Add(5 * time.Minute).Format(time.RFC3339)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, closeServer := digitrafficFixture(t, test.mutate)
			defer closeServer()
			snapshot, err := client.Sync(context.Background())
			if err == nil || client.Status().Healthy || len(snapshot.Events) != 0 {
				t.Fatalf("invalid measurements must not be emitted: err=%v status=%+v", err, client.Status())
			}
		})
	}
}

func TestDigitrafficConfigDefaultsToVerifiedFixedWindowStations(t *testing.T) {
	t.Setenv("DIGITRAFFIC_SOURCE_ENABLED", "true")
	t.Setenv("DIGITRAFFIC_STATION_IDS", "")
	cfg := DigitrafficConfigFromEnv()
	if !cfg.Enabled || fmt.Sprint(cfg.StationIDs) != "[23014 23015]" || cfg.SourceName != DigitrafficSourceName {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	client, err := NewDigitrafficClient(cfg)
	if err != nil || client == nil {
		t.Fatalf("invalid default config: %v", err)
	}
}

func TestDigitrafficLiveVerifiedStations(t *testing.T) {
	if os.Getenv("DIGITRAFFIC_LIVE_TEST") != "true" {
		t.Skip("live source test is opt-in")
	}
	client, err := NewDigitrafficClient(DigitrafficConfig{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	snapshot, err := client.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Stations) != 2 || len(snapshot.Events) != 4 {
		t.Fatalf("expected 2 verified stations and 4 fixed-window observations: %+v", snapshot)
	}
	for _, event := range snapshot.Events {
		if !strings.HasPrefix(event.Event.IntersectionID, "digitraffic-lapinjarvi:") {
			t.Fatal(event.Event.IntersectionID)
		}
		t.Logf("station=%d direction=%d window=%s rate=%g kpl/h count=%d speed=%g km/h", event.StationID, event.Direction, event.WindowStart.Format(time.RFC3339), event.FlowRateKplH, event.Event.VehicleCount, event.Event.AvgSpeed)
	}
}
