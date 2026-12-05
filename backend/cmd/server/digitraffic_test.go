package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"traffic-platform/internal/model"
	"traffic-platform/internal/source"
	"traffic-platform/internal/store"
)

func TestDigitrafficSyncAndPublicAPIPreserveProvenanceAndIdempotence(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", source.DigitrafficSourceName)
	path := filepath.Join(t.TempDir(), "digitraffic.db")
	platformStore, err := store.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	window := time.Now().UTC().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	var failUpstream atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) < 2 || parts[0] != "stations" {
			http.NotFound(w, r)
			return
		}
		stationID, parseErr := strconv.Atoi(parts[1])
		if parseErr != nil || (stationID != 23014 && stationID != 23015) {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Digitraffic-User") == "" {
			t.Error("official identification header missing")
		}
		w.Header().Set("Content-Type", "application/json")
		if len(parts) == 2 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": stationID, "type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": []float64{26.302983, 60.699375}},
				"properties": map[string]any{"id": stationID, "tmsNumber": stationID - 23000, "name": fmt.Sprintf("Road 6 Lapinjärvi %d", stationID), "municipality": "Lapinjärvi", "direction1Municipality": "Kouvola", "direction2Municipality": "Porvoo", "sensors": []int{5016, 5019, 5022, 5025}, "collectionStatus": "GATHERING", "roadAddress": map[string]any{"roadNumber": 6}},
			})
			return
		}
		if len(parts) != 3 || parts[2] != "data" {
			http.NotFound(w, r)
			return
		}
		values := make([]map[string]any, 0, 4)
		for _, sensor := range []struct {
			id    int
			unit  string
			value float64
		}{{5016, "kpl/h", 120}, {5019, "kpl/h", 72}, {5022, "km/h", 80}, {5025, "km/h", 60}} {
			values = append(values, map[string]any{"id": sensor.id, "stationId": stationID, "unit": sensor.unit, "value": sensor.value, "timeWindowStart": window.Format(time.RFC3339), "timeWindowEnd": window.Add(5 * time.Minute).Format(time.RFC3339), "measuredTime": time.Now().UTC().Format(time.RFC3339)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": stationID, "dataUpdatedTime": time.Now().UTC().Format(time.RFC3339), "sensorValues": values})
	}))
	defer upstream.Close()
	client, err := source.NewDigitrafficClient(source.DigitrafficConfig{Enabled: true, StationsURL: upstream.URL + "/stations", DataURL: upstream.URL + "/stations", StationIDs: []int{23014, 23015}, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	syncDigitraffic(context.Background(), platformStore, client)
	syncDigitraffic(context.Background(), platformStore, client)
	if got := client.Status(); !got.Healthy || got.RecordsInserted != 4 || got.RecordsDuplicate != 4 || got.RecordsRejected != 0 {
		t.Fatalf("unexpected sync result: %+v", got)
	}
	if platformStore.DataStatus().TotalEvents != 4 || platformStore.Overview().TotalVehicles != 32 || platformStore.Overview().AvgSpeed != 72.5 {
		t.Fatalf("unexpected normalized metrics: status=%+v overview=%+v", platformStore.DataStatus(), platformStore.Overview())
	}
	api := newHandlerWithSources(platformStore, nil, nil, client)
	providerResponse := assertJSONStatus(t, api, http.MethodGet, "/api/traffic/digitraffic", nil, http.StatusOK, http.Header{}, nil)
	var provider struct {
		Status    source.Status              `json:"status"`
		Snapshot  source.DigitrafficSnapshot `json:"snapshot"`
		Semantics string                     `json:"semantics"`
	}
	if err := json.Unmarshal(providerResponse.Data, &provider); err != nil {
		t.Fatal(err)
	}
	if len(provider.Snapshot.Stations) != 2 || len(provider.Snapshot.Events) != 4 || !strings.Contains(provider.Semantics, "实际观测窗口") || provider.Snapshot.Stations[0].TMSNumber != 14 {
		t.Fatalf("provider API lost metadata/semantics: %s", providerResponse.Data)
	}
	for _, item := range provider.Snapshot.Events {
		if !item.CountEstimated || item.Event.Source != source.DigitrafficSourceName || item.Event.EventTime != window {
			t.Fatalf("event provenance incorrect: %+v", item)
		}
	}
	rankingResponse := assertJSONStatus(t, api, http.MethodGet, "/api/dashboard/intersections/top?limit=10", nil, http.StatusOK, http.Header{}, nil)
	var ranking []model.IntersectionSummary
	if err := json.Unmarshal(rankingResponse.Data, &ranking); err != nil {
		t.Fatal(err)
	}
	if len(ranking) != 4 {
		t.Fatalf("expected four real monitored directions: %+v", ranking)
	}
	for _, item := range ranking {
		if !strings.HasPrefix(item.IntersectionID, source.DigitrafficSourceName+":") || item.Zone != "Lapinjärvi" {
			t.Fatalf("wrong station mapping: %+v", item)
		}
	}
	start := window.Add(-5 * time.Minute)
	end := window.Add(5 * time.Minute)
	trend := platformStore.TrendFiltered(model.TrendQuery{Interval: "5m", StartTime: &start, EndTime: &end})
	if len(trend.Points) != 2 || trend.Points[0].HasData || !trend.Points[1].HasData || trend.Points[1].TotalVehicles != 32 {
		t.Fatalf("missing and complete fixed windows conflated: %+v", trend.Points)
	}
	statusResponse := assertJSONStatus(t, api, http.MethodGet, "/api/admin/data-status", nil, http.StatusOK, http.Header{}, nil)
	var status model.DataStatus
	if err := json.Unmarshal(statusResponse.Data, &status); err != nil {
		t.Fatal(err)
	}
	if status.ActiveMetricSource != source.DigitrafficSourceName || status.DemoEnabled || len(status.ExternalSources) != 1 || status.ExternalSources[0].RecordsInserted != 4 || status.ExternalSources[0].SyncState != "ok" || status.ExternalSources[0].StationsTotal != 2 || status.ExternalSources[0].StationsAvailable != 2 || len(status.ExternalSources[0].StationFailures) != 0 {
		t.Fatalf("status API missing real provenance: %s", statusResponse.Data)
	}
	lastSuccess := *provider.Status.LastSuccessAt

	failUpstream.Store(true)
	syncDigitraffic(context.Background(), platformStore, client)
	failed := assertJSONStatus(t, api, http.MethodGet, "/api/traffic/digitraffic", nil, http.StatusOK, http.Header{}, nil)
	if err := json.Unmarshal(failed.Data, &provider); err != nil {
		t.Fatal(err)
	}
	if provider.Status.Healthy || provider.Status.SyncState != "failed" || provider.Status.StationsTotal != 2 || provider.Status.StationsAvailable != 0 || len(provider.Status.StationFailures) != 2 || provider.Status.LastError == "" || len(provider.Snapshot.Events) != 4 || platformStore.DataStatus().TotalEvents != 4 || provider.Status.LastSuccessAt == nil || !provider.Status.LastSuccessAt.Equal(lastSuccess) {
		t.Fatalf("failure should retain snapshot without inventing new observations: %s", failed.Data)
	}
	failedStatusResponse := assertJSONStatus(t, api, http.MethodGet, "/api/admin/data-status", nil, http.StatusOK, http.Header{}, nil)
	if err := json.Unmarshal(failedStatusResponse.Data, &status); err != nil {
		t.Fatal(err)
	}
	if len(status.ExternalSources) != 1 || status.ExternalSources[0].SyncState != "failed" || status.ExternalSources[0].StationsAvailable != 0 || len(status.ExternalSources[0].StationFailures) != 2 {
		t.Fatalf("admin status mapping lost the failed station sync details: %s", failedStatusResponse.Data)
	}
	reopened, err := store.Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if reopened.DataStatus().TotalEvents != 4 || reopened.Overview().TotalVehicles != 32 || len(reopened.TopIntersections(10)) != 4 {
		t.Fatal("synchronized data/registered stations were not persisted")
	}
}
