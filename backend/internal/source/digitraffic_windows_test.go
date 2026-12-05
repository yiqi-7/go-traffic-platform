package source

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func directionalWindowFixture(stationID int, start time.Time, minutes int) []digitrafficSensorValue {
	var values []digitrafficSensorValue
	for direction := 1; direction <= 2; direction++ {
		for index, kind := range []string{"OHITUKSET", "KESKINOPEUS"} {
			unit, value := "kpl/h", 120.0
			if index == 1 {
				unit, value = "km/h", 80.0
			}
			values = append(values, digitrafficSensorValue{ID: minutes*100 + direction*10 + index, StationID: stationID, Name: fmt.Sprintf("%s_%dMIN_KIINTEA_SUUNTA%d", kind, minutes, direction), Unit: unit, Value: value, TimeWindowStart: start.Format(time.RFC3339), TimeWindowEnd: start.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339)})
		}
	}
	return values
}

func TestDirectionalWindowRejectsLaneSubsetsAndMismatchedDurations(t *testing.T) {
	station := DigitrafficStation{ID: 23011, Intersection1: "a", Intersection2: "b"}
	start := time.Now().UTC().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	for _, test := range []struct {
		name   string
		change func([]digitrafficSensorValue)
	}{
		{"lane subset", func(v []digitrafficSensorValue) {
			for i := range v {
				v[i].Name += "_MS1"
			}
		}},
		{"wrong duration", func(v []digitrafficSensorValue) {
			for i := range v {
				v[i].TimeWindowStart = start.Add(-time.Minute).Format(time.RFC3339)
			}
		}},
		{"sliding values with timestamps", func(v []digitrafficSensorValue) {
			for i := range v {
				v[i].Name = fmt.Sprintf("OHITUKSET_5MIN_LIUKUVA_SUUNTA%d", i/2+1)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := directionalWindowFixture(station.ID, start, 5)
			test.change(values)
			if events := buildDigitrafficEvents(station, values, "test"); len(events) > 0 {
				t.Fatalf("invalid direction subset accepted: %+v", events)
			}
		})
	}
}

func TestStaleFiveMinuteWindowFallsBackToFreshHour(t *testing.T) {
	station := DigitrafficStation{ID: 23011, Intersection1: "a", Intersection2: "b"}
	five := time.Now().UTC().Truncate(5 * time.Minute).Add(-time.Hour)
	hour := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	values := append(directionalWindowFixture(station.ID, five, 5), directionalWindowFixture(station.ID, hour, 60)...)
	events := buildDigitrafficEvents(station, values, "test")
	if len(events) != 2 || events[0].Event.WindowSeconds != 3600 || events[0].Event.MeasurementKind != "rate" || events[0].Event.VehicleCount != 120 {
		t.Fatalf("expected native hourly fallback: %+v", events)
	}
}

func TestDigitrafficLiveRoute1MultiRegion(t *testing.T) {
	if os.Getenv("DIGITRAFFIC_LIVE_TEST") != "true" {
		t.Skip("live source test is opt-in")
	}
	client, err := NewDigitrafficClient(DigitrafficConfig{Enabled: true, StationIDs: []int{23014, 23015, 23007, 23008, 23011, 23131}, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	snapshot, err := client.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	regions := map[string]bool{}
	for _, station := range snapshot.Stations {
		regions[station.Municipality] = true
	}
	if len(snapshot.Stations) != 6 || len(snapshot.Events) != 12 || !regions["Helsinki"] || !regions["Vantaa"] || !regions["Lapinjärvi"] {
		t.Fatalf("unexpected real coverage: stations=%d events=%d regions=%v", len(snapshot.Stations), len(snapshot.Events), regions)
	}
	for _, event := range snapshot.Events {
		t.Logf("station=%d direction=%d window=%ds count=%d speed=%.1f", event.StationID, event.Direction, event.Event.WindowSeconds, event.Event.VehicleCount, event.Event.AvgSpeed)
	}
}
