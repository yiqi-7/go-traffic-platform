package source

import (
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDigitrafficHistoryAggregatesLocalDayAndValidatesRows(t *testing.T) {
	rows := []string{
		"14;26;330;0;4;28;700;3.4;1;1;1;96;0;0;0;0",
		"14;26;330;0;4;29;990;3.4;1;1;1;84;0;0;0;0",
		"14;26;330;0;6;1;0;3.4;2;2;9;60;0;0;0;0",
		"14;26;330;0;6;2;0;3.4;2;2;1;66;1;0;0;0",
		"14;26;331;0;6;3;0;3.4;2;2;1;66;0;0;0;0",
		"15;26;330;0;6;3;0;3.4;2;2;1;66;0;0;0;0",
		"14;26;330;0;6;3;1000;3.4;2;2;1;66;0;0;0;0",
		"14;26;330;-1;6;3;0;3.4;2;2;1;66;0;0;0;0",
		"14;26;330;0;6;3;0;3.4;0;2;1;66;0;0;0;0",
		"14;26;330;0;6;3;0;3.4;2;2;10;66;0;0;0;0",
		"14;26;330;0;6;3;0;3.4;2;2;1;NaN;0;0;0;0",
		"invalid;csv",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lamraw_14_26_330.csv" || r.Header.Get("Digitraffic-User") != "test-app" {
			t.Errorf("unexpected request: %s %#v", r.URL.Path, r.Header)
		}
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		_, _ = fmt.Fprint(gz, strings.Join(rows, "\n"))
	}))
	defer srv.Close()
	client, err := NewDigitrafficHistoryClient(DigitrafficHistoryConfig{BaseURL: srv.URL, SourceName: "digitraffic-test", UserAgent: "test-app"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.FetchDay(context.Background(), DigitrafficStation{ID: 23014}, 14, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if result.RowsRead != 12 || result.RowsAccepted != 3 || result.RowsRejected != 9 || len(result.Events) != 2 {
		t.Fatalf("unexpected result: %+v", result)
	}
	first := result.Events[0]
	if first.Event.VehicleCount != 2 || first.Event.AvgSpeed != 90 || first.Event.EventTime.Format(time.RFC3339) != "2026-11-25T22:00:00Z" || first.CountEstimated {
		t.Fatalf("wrong first event: %+v", first)
	}
	wantID := fmt.Sprintf("digitraffic-test:23014:1:%d", first.WindowStart.Unix())
	if first.Event.ID != wantID || first.Event.IntersectionID != "digitraffic-test:23014:1" {
		t.Fatalf("ID not shared with live: %+v", first)
	}
	if result.Events[1].Event.VehicleCount != 1 || result.Events[1].Event.AvgSpeed != 60 {
		t.Fatalf("wrong direction 2: %+v", result.Events[1])
	}
}

func TestDigitrafficHistoryActualLapinjarviSamples(t *testing.T) {
	for _, tc := range []struct{ tms, station, rows, valid, windows int }{{14, 23014, 5089, 5089, 0}, {15, 23015, 5690, 5648, 0}} {
		t.Run(fmt.Sprint(tc.tms), func(t *testing.T) {
			file := fmt.Sprintf("../../../docs/data-source-research/digitraffic-lapinjarvi-%d-2026-11-26.csv", tc.tms)
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
			defer srv.Close()
			client, err := NewDigitrafficHistoryClient(DigitrafficHistoryConfig{BaseURL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			result, err := client.FetchDay(context.Background(), DigitrafficStation{ID: tc.station}, tc.tms, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			if result.RowsRead != tc.rows || result.RowsAccepted != tc.valid || result.RowsRejected != tc.rows-tc.valid {
				t.Fatalf("unexpected raw sample counts: %+v", result)
			}
			total := 0
			for _, event := range result.Events {
				total += event.Event.VehicleCount
				if event.CountEstimated || event.Event.AvgSpeed < 2 || event.Event.AvgSpeed >= 199 {
					t.Fatalf("invalid sample event: %+v", event)
				}
			}
			if total != tc.valid || len(result.Events) == 0 || len(result.Events) > 576 {
				t.Fatalf("wrong total or windows: total=%d windows=%d", total, len(result.Events))
			}
			t.Logf("raw=%d valid=%d rejected=%d occupied direction windows=%d", result.RowsRead, result.RowsAccepted, result.RowsRejected, len(result.Events))
		})
	}
}

func TestDigitrafficHistoryErrorsAndEmptyFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	client, err := NewDigitrafficHistoryClient(DigitrafficHistoryConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	result, err := client.FetchDay(context.Background(), DigitrafficStation{ID: 23014}, 14, time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC))
	if err != nil || len(result.Events) != 0 {
		t.Fatalf("empty file must not invent zero windows: %+v %v", result, err)
	}
	_, err = client.FetchDay(context.Background(), DigitrafficStation{ID: 23014}, 14, time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("ambiguous daylight-saving date must not be silently parsed")
	}
	if _, err = NewDigitrafficHistoryClient(DigitrafficHistoryConfig{SourceName: "simulator"}); err == nil {
		t.Fatal("simulator name must be rejected")
	}
}
