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

func TestDigitrafficSyncKeepsHealthyStationsWhenOneStationFails(t *testing.T) {
	start := time.Now().UTC().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	makeMetadata := func(id int) digitrafficFeature {
		metadata := digitrafficFeature{ID: id}
		metadata.Geometry.Coordinates = []float64{26.3, 60.7}
		metadata.Properties.ID = id
		metadata.Properties.TMSNumber = id
		metadata.Properties.Name = fmt.Sprintf("station-%d", id)
		metadata.Properties.Municipality = "Lapinjärvi"
		metadata.Properties.CollectionStatus = "GATHERING"
		metadata.Properties.Direction1Municipality = "Kouvola"
		metadata.Properties.Direction2Municipality = "Porvoo"
		return metadata
	}
	makeData := func(id int, complete bool) digitrafficDataResponse {
		data := digitrafficDataResponse{ID: id, DataUpdatedTime: time.Now().UTC().Format(time.RFC3339)}
		for _, item := range []struct {
			id   int
			unit string
			v    float64
		}{{5016, "kpl/h", 120}, {5019, "kpl/h", 72}, {5022, "km/h", 87}, {5025, "km/h", 95}} {
			data.SensorValues = append(data.SensorValues, digitrafficSensorValue{ID: item.id, StationID: id, Unit: item.unit, Value: item.v, TimeWindowStart: start.Format(time.RFC3339), TimeWindowEnd: start.Add(5 * time.Minute).Format(time.RFC3339)})
		}
		if !complete {
			data.SensorValues = data.SensorValues[:3]
		}
		return data
	}
	metadata := map[int]digitrafficFeature{23014: makeMetadata(23014), 23015: makeMetadata(23015)}
	data := map[int]digitrafficDataResponse{23014: makeData(23014, true), 23015: makeData(23015, false)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var id int
		if _, err := fmt.Sscanf(r.URL.Path, "/stations/%d", &id); err != nil {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/data") {
			_ = json.NewEncoder(w).Encode(data[id])
			return
		}
		_ = json.NewEncoder(w).Encode(metadata[id])
	}))
	defer server.Close()
	client, err := NewDigitrafficClient(DigitrafficConfig{Enabled: true, StationsURL: server.URL + "/stations", DataURL: server.URL + "/stations", StationIDs: []int{23014, 23015}, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := client.Sync(context.Background())
	if err != nil {
		t.Fatalf("a single station failure must not fail the complete sync: %v", err)
	}
	if len(snapshot.Events) != 2 || len(snapshot.Stations) != 2 {
		t.Fatalf("expected one healthy station snapshot, got stations=%d events=%d", len(snapshot.Stations), len(snapshot.Events))
	}
	status := client.Status()
	if status.Healthy || status.SyncState != "partial" || status.StationsTotal != 2 || status.StationsAvailable != 1 || len(status.StationFailures) != 1 || status.StationFailures[0].StationID != 23015 || status.StationFailures[0].Reason != "incomplete directional pair" || !strings.Contains(status.LastError, "station 23015") || status.RecordsObserved != 2 {
		t.Fatalf("partial sync status did not expose failed station: %+v", status)
	}
	data[23015] = makeData(23015, true)
	if _, err := client.Sync(context.Background()); err != nil {
		t.Fatalf("sync should recover when the station publishes a complete pair: %v", err)
	}
	status = client.Status()
	if !status.Healthy || status.SyncState != "ok" || status.StationsTotal != 2 || status.StationsAvailable != 2 || len(status.StationFailures) != 0 {
		t.Fatalf("recovered sync did not clear station failures: %+v", status)
	}
	lastSuccess := *status.LastSuccessAt
	data[23014] = makeData(23014, false)
	data[23015] = makeData(23015, false)
	if _, err := client.Sync(context.Background()); err == nil {
		t.Fatal("sync with no complete stations should fail")
	}
	status = client.Status()
	if status.Healthy || status.SyncState != "failed" || status.StationsTotal != 2 || status.StationsAvailable != 0 || len(status.StationFailures) != 2 || status.LastSuccessAt == nil || !status.LastSuccessAt.Equal(lastSuccess) {
		t.Fatalf("total failure must preserve last success and expose zero current stations: %+v (previous %s)", status, lastSuccess)
	}
	if got := client.Snapshot(); len(got.Events) != 4 {
		t.Fatalf("total failure must retain the most recent usable snapshot, got %d events", len(got.Events))
	}
	data[23014] = makeData(23014, true)
	unavailableMetadata := metadata[23015]
	unavailableMetadata.Properties.CollectionStatus = "MAINTENANCE"
	metadata[23015] = unavailableMetadata
	if _, err := client.Sync(context.Background()); err != nil {
		t.Fatalf("one metadata failure should still allow the healthy station to sync: %v", err)
	}
	status = client.Status()
	if status.SyncState != "partial" || status.StationsTotal != 2 || status.StationsAvailable != 1 || len(status.StationFailures) != 1 || status.StationFailures[0].StationID != 23015 || !strings.Contains(status.StationFailures[0].Reason, "not gathering") {
		t.Fatalf("metadata failure did not retain station-specific details: %+v", status)
	}
	if stations, err := client.FetchStations(context.Background()); err != nil || len(stations) != 1 {
		t.Fatalf("metadata fetch used by backfill must retain available stations: stations=%d err=%v", len(stations), err)
	}
}

func TestDigitrafficStatusRecomputesStationAvailabilityWithoutChangingSnapshot(t *testing.T) {
	client, closeServer := digitrafficFixture(t, nil)
	defer closeServer()
	if _, err := client.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	client.mu.Lock()
	second := append([]DigitrafficEvent(nil), client.snapshot.Events...)
	for i := range second {
		second[i].StationID = 23015
	}
	client.snapshot.Events = append(client.snapshot.Events, second...)
	client.status.StationsTotal = 2
	client.status.StationsAvailable = 2
	for i := 0; i < 2; i++ {
		client.snapshot.Events[i].WindowStart = time.Now().UTC().Add(-35 * time.Minute)
		client.snapshot.Events[i].WindowEnd = time.Now().UTC().Add(-30 * time.Minute)
	}
	client.mu.Unlock()
	status := client.Status()
	if status.Healthy || status.SyncState != "partial" || status.StationsAvailable != 1 || len(status.StationFailures) != 1 || status.StationFailures[0].StationID != 23014 || !strings.Contains(status.LastError, "stale") {
		t.Fatalf("expired station should degrade availability to partial: %+v", status)
	}
	status.StationFailures[0].Reason = "caller mutation"
	if got := client.Status(); strings.Contains(got.StationFailures[0].Reason, "caller mutation") {
		t.Fatalf("status failures must not share storage with another caller: %+v", got)
	}
	client.mu.Lock()
	for i := 2; i < 4; i++ {
		client.snapshot.Events[i].WindowStart = time.Now().UTC().Add(-35 * time.Minute)
		client.snapshot.Events[i].WindowEnd = time.Now().UTC().Add(-30 * time.Minute)
	}
	client.mu.Unlock()
	if got := client.Status(); got.SyncState != "failed" || got.StationsAvailable != 0 || len(got.StationFailures) != 2 {
		t.Fatalf("all expired stations should expose failed availability: %+v", got)
	}
	if len(client.Snapshot().Events) != 4 {
		t.Fatal("status expiration must not remove retained observations")
	}
}

func TestBuildDigitrafficEventsFallsBackToSixtyMinuteFixedDirectionalPair(t *testing.T) {
	station := DigitrafficStation{
		ID: 23011, Intersection1: "digitraffic-helsinki:23011:1", Intersection2: "digitraffic-helsinki:23011:2",
	}
	start := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	end := start.Add(time.Hour)
	values := []digitrafficSensorValue{
		{ID: 5054, StationID: 23011, Name: "OHITUKSET_60MIN_KIINTEA_SUUNTA1", Unit: "kpl/h", Value: 1657, TimeWindowStart: start.Format(time.RFC3339), TimeWindowEnd: end.Format(time.RFC3339)},
		{ID: 5055, StationID: 23011, Name: "OHITUKSET_60MIN_KIINTEA_SUUNTA2", Unit: "kpl/h", Value: 1319, TimeWindowStart: start.Format(time.RFC3339), TimeWindowEnd: end.Format(time.RFC3339)},
		{ID: 5056, StationID: 23011, Name: "KESKINOPEUS_60MIN_KIINTEA_SUUNTA1", Unit: "km/h", Value: 50, TimeWindowStart: start.Format(time.RFC3339), TimeWindowEnd: end.Format(time.RFC3339)},
		{ID: 5057, StationID: 23011, Name: "KESKINOPEUS_60MIN_KIINTEA_SUUNTA2", Unit: "km/h", Value: 59, TimeWindowStart: start.Format(time.RFC3339), TimeWindowEnd: end.Format(time.RFC3339)},
	}
	events := buildDigitrafficEvents(station, values, "digitraffic-helsinki")
	if len(events) != 2 {
		t.Fatalf("expected two directional events, got %d: %+v", len(events), events)
	}
	if events[0].Event.VehicleCount != 1657 || events[1].Event.VehicleCount != 1319 {
		t.Fatalf("hourly rate must equal one-hour count: %+v", events)
	}
	if events[0].CountEstimated || events[1].CountEstimated || events[0].WindowEnd.Sub(events[0].WindowStart) != time.Hour {
		t.Fatalf("unexpected one-hour window semantics: %+v", events)
	}
	if events[0].FlowSensorID != 5054 || events[1].SpeedSensorID != 5057 {
		t.Fatalf("wrong dynamic sensor selection: %+v", events)
	}
	if !strings.HasSuffix(events[0].Event.ID, ":3600") {
		t.Fatalf("longer window ID must include duration: %+v", events[0].Event)
	}
}

func TestDigitrafficEventIDKeepsFiveMinuteCompatibilityAndSeparatesWindows(t *testing.T) {
	start := time.Date(2026, 11, 29, 11, 0, 0, 0, time.UTC)
	five := digitrafficEventID("source", 23011, 1, start, 5*time.Minute)
	hour := digitrafficEventID("source", 23011, 1, start, time.Hour)
	if five != "source:23011:1:"+fmt.Sprint(start.Unix()) || hour == five || !strings.HasSuffix(hour, ":3600") {
		t.Fatalf("unexpected window IDs: five=%s hour=%s", five, hour)
	}
}

func TestParseDigitrafficTimeSupportsFinnishLocalAndRFC3339Forms(t *testing.T) {
	local, err := parseDigitrafficTime("2026-11-29 11:45:34")
	if err != nil {
		t.Fatal(err)
	}
	if got := local.Format(time.RFC3339); got != "2026-11-29T09:45:34Z" {
		t.Fatalf("Finnish local timestamp was not converted to UTC: %s", got)
	}
	rfc, err := parseDigitrafficTime("2026-11-29T09:45:34Z")
	if err != nil || !rfc.Equal(local) {
		t.Fatalf("RFC3339 timestamp mismatch: local=%s rfc=%s err=%v", local, rfc, err)
	}
}

func TestBuildDigitrafficEventsPrefersFiveMinutePair(t *testing.T) {
	station := DigitrafficStation{ID: 23011, Intersection1: "a", Intersection2: "b"}
	start5 := time.Now().UTC().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	start60 := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	values := []digitrafficSensorValue{
		{ID: 5064, StationID: 23011, Name: "OHITUKSET_5MIN_KIINTEA_SUUNTA1", Unit: "kpl/h", Value: 120, TimeWindowStart: start5.Format(time.RFC3339), TimeWindowEnd: start5.Add(5 * time.Minute).Format(time.RFC3339)},
		{ID: 5068, StationID: 23011, Name: "OHITUKSET_5MIN_KIINTEA_SUUNTA2", Unit: "kpl/h", Value: 72, TimeWindowStart: start5.Format(time.RFC3339), TimeWindowEnd: start5.Add(5 * time.Minute).Format(time.RFC3339)},
		{ID: 5054, StationID: 23011, Name: "OHITUKSET_60MIN_KIINTEA_SUUNTA1", Unit: "kpl/h", Value: 1657, TimeWindowStart: start60.Format(time.RFC3339), TimeWindowEnd: start60.Add(time.Hour).Format(time.RFC3339)},
		{ID: 5055, StationID: 23011, Name: "OHITUKSET_60MIN_KIINTEA_SUUNTA2", Unit: "kpl/h", Value: 1319, TimeWindowStart: start60.Format(time.RFC3339), TimeWindowEnd: start60.Add(time.Hour).Format(time.RFC3339)},
		{ID: 5122, StationID: 23011, Name: "KESKINOPEUS_5MIN_KIINTEA_SUUNTA1", Unit: "km/h", Value: 52, TimeWindowStart: start5.Format(time.RFC3339), TimeWindowEnd: start5.Add(5 * time.Minute).Format(time.RFC3339)},
		{ID: 5125, StationID: 23011, Name: "KESKINOPEUS_5MIN_KIINTEA_SUUNTA2", Unit: "km/h", Value: 61, TimeWindowStart: start5.Format(time.RFC3339), TimeWindowEnd: start5.Add(5 * time.Minute).Format(time.RFC3339)},
		{ID: 5056, StationID: 23011, Name: "KESKINOPEUS_60MIN_KIINTEA_SUUNTA1", Unit: "km/h", Value: 50, TimeWindowStart: start60.Format(time.RFC3339), TimeWindowEnd: start60.Add(time.Hour).Format(time.RFC3339)},
		{ID: 5057, StationID: 23011, Name: "KESKINOPEUS_60MIN_KIINTEA_SUUNTA2", Unit: "km/h", Value: 59, TimeWindowStart: start60.Format(time.RFC3339), TimeWindowEnd: start60.Add(time.Hour).Format(time.RFC3339)},
	}
	events := buildDigitrafficEvents(station, values, "test")
	if len(events) != 2 || events[0].WindowEnd.Sub(events[0].WindowStart) != 5*time.Minute || events[0].Event.VehicleCount != 10 {
		t.Fatalf("five-minute pair must be preferred: %+v", events)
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
	for i := range client.snapshot.Events {
		client.snapshot.Events[i].WindowStart = time.Now().UTC().Add(-31 * time.Minute)
		client.snapshot.Events[i].WindowEnd = time.Now().UTC().Add(-26 * time.Minute)
	}
	client.mu.Unlock()
	status := client.Status()
	if status.Healthy || status.SyncState != "failed" || status.StationsAvailable != 0 || !strings.Contains(status.LastError, "stale") || status.RecordsInserted != 1 || status.RecordsDuplicate != 2 || status.RecordsRejected != 3 {
		t.Fatalf("unexpected status: %+v", status)
	}
	if len(client.Snapshot().Events) != 2 {
		t.Fatal("last snapshot must be retained")
	}
}

func TestDigitrafficSixtyMinuteWindowStaleAllowance(t *testing.T) {
	client, closeServer := digitrafficFixture(t, nil)
	defer closeServer()
	if _, err := client.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	client.mu.Lock()
	for i := range client.snapshot.Events {
		client.snapshot.Events[i].WindowStart = now.Add(-90 * time.Minute)
		client.snapshot.Events[i].WindowEnd = now.Add(-30 * time.Minute)
	}
	client.mu.Unlock()
	if status := client.Status(); !status.Healthy {
		t.Fatalf("one-hour window should tolerate 30 minutes after end: %+v", status)
	}
	client.mu.Lock()
	for i := range client.snapshot.Events {
		client.snapshot.Events[i].WindowEnd = now.Add(-71 * time.Minute)
	}
	client.mu.Unlock()
	if status := client.Status(); status.Healthy || !strings.Contains(status.LastError, "stale") {
		t.Fatalf("one-hour window should expire after 70 minutes: %+v", status)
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
