package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"traffic-platform/internal/model"
	"traffic-platform/internal/source"
	"traffic-platform/internal/store"
)

func TestWeathercamStreamSendsMetadataAndLatestJPEG(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/stations":
			_, _ = w.Write([]byte(`{"features":[{"id":"C01503","geometry":{"coordinates":[23.99616,60.05374]},"properties":{"id":"C01503","name":"Test camera","collectionStatus":"GATHERING","presets":[{"id":"C0150301","inCollection":true}]}}]}`))
		case "/stations/data":
			_, _ = w.Write([]byte(`{"dataUpdatedTime":"2026-11-27T12:45:00Z","stations":[{"id":"C01503","dataUpdatedTime":"2026-11-27T12:45:00Z","presets":[{"id":"C0150301","measuredTime":"2026-11-27T12:45:00Z"}]}]}`))
		case "/C0150301.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("jpeg-frame"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	client, err := source.NewDigitrafficWeathercamClient(source.WeathercamConfig{Enabled: true, StationsURL: upstream.URL + "/stations", DataURL: upstream.URL + "/stations/data", ImageBaseURL: upstream.URL, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	api := newHandlerWithWeathercamSources(store.New(), nil, client, nil)
	server := httptest.NewServer(api)
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/traffic/weathercams/stream?stationId=C01503&presetId=C0150301"
	conn, response, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("dial weathercam stream: %v status=%s body=%s", err, response.Status, body)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	messageType, metadata, err := conn.ReadMessage()
	if err != nil || messageType != websocket.TextMessage || !bytes.Contains(metadata, []byte(`"type":"frame"`)) {
		t.Fatalf("metadata frame: type=%d body=%s err=%v", messageType, metadata, err)
	}
	messageType, frame, err := conn.ReadMessage()
	if err != nil || messageType != websocket.BinaryMessage || string(frame) != "jpeg-frame" {
		t.Fatalf("jpeg frame: type=%d body=%q err=%v", messageType, frame, err)
	}
}

func TestWeathercamReplayEndpointReportsDisabledSource(t *testing.T) {
	api := newHandlerWithWeathercamReplaySources(store.New(), nil, nil, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/traffic/weathercams/replay?stationId=C1&presetId=P1", nil)
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req)
	if response.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotImplemented)
	}
	if !strings.Contains(response.Body.String(), "REPLAY_DISABLED") {
		t.Fatalf("response = %s", response.Body.String())
	}
}

func TestIntersectionsEndpointLimitZeroReturnsAllObservablePoints(t *testing.T) {
	t.Setenv("DEMO_DATA", "true")
	t.Setenv("TRAFFIC_ACTIVE_SOURCE", "")
	platformStore := store.New()
	api := newHandler(platformStore)
	response := assertJSONStatus(t, api, http.MethodGet, "/api/dashboard/intersections/top?limit=0", nil, http.StatusOK, http.Header{}, nil)
	var ranking []model.IntersectionSummary
	if err := json.Unmarshal(response.Data, &ranking); err != nil {
		t.Fatal(err)
	}
	if len(ranking) != 10 {
		t.Fatalf("limit=0 returned %d observable points, want all 10: %+v", len(ranking), ranking)
	}
	for index, item := range ranking {
		if item.Rank != index+1 {
			t.Fatalf("ranking position %d has rank %d", index+1, item.Rank)
		}
		if index > 0 && ranking[index-1].CongestionIndex < item.CongestionIndex {
			t.Fatalf("ranking is not sorted by congestion: %+v", ranking)
		}
	}
}

func TestDashboardRegionsExcludeWeathercamMunicipalities(t *testing.T) {
	t.Setenv("DEMO_DATA", "true")
	platformStore := store.New()
	weathercam := &source.WeathercamClient{}
	api := newHandlerWithWeathercamSources(platformStore, nil, weathercam, nil)
	response := assertJSONStatus(t, api, http.MethodGet, "/api/dashboard/regions", nil, http.StatusOK, http.Header{}, nil)
	var payload struct {
		Regions []string `json:"regions"`
	}
	if err := json.Unmarshal(response.Data, &payload); err != nil {
		t.Fatal(err)
	}
	want := platformStore.Regions()
	if len(payload.Regions) != len(want) {
		t.Fatalf("dashboard regions = %+v, want metric regions %+v", payload.Regions, want)
	}
	for index, region := range want {
		if payload.Regions[index] != region {
			t.Fatalf("dashboard regions = %+v, want metric regions %+v", payload.Regions, want)
		}
	}
}

type responseEnvelope struct {
	Code       any             `json:"code"`
	Message    string          `json:"message"`
	Data       json.RawMessage `json:"data"`
	RequestID  string          `json:"requestId"`
	Pagination *pagination     `json:"pagination"`
}

func TestAggregateOnceRunsDemoAndAggregationAsOneJob(t *testing.T) {
	t.Setenv("DEMO_DATA", "true")
	platformStore := store.New()
	before := platformStore.DataStatus()
	aggregateOnce(platformStore, time.Now().UTC())
	after := platformStore.DataStatus()
	if after.AggregationRuns < before.AggregationRuns+2 {
		t.Fatalf("aggregation job should record 1m and 5m runs: before=%+v after=%+v", before, after)
	}
	if len(after.DataSources) == 0 || after.TotalEvents < before.TotalEvents {
		t.Fatalf("aggregation job should keep the demo event pipeline intact: before=%+v after=%+v", before, after)
	}
}

func TestEndToEndHTTPDataPipeline(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	t.Setenv("FRONTEND_DIR", t.TempDir())
	frontend := []byte("<!doctype html><title>traffic route fallback</title>")
	if err := os.WriteFile(filepath.Join(os.Getenv("FRONTEND_DIR"), "index.html"), frontend, 0o600); err != nil {
		t.Fatal(err)
	}
	platformStore, err := store.Open(t.TempDir()+"/http-e2e.db", "")
	if err != nil {
		t.Fatal(err)
	}
	api := newTestAPI(platformStore)

	assertJSONStatus(t, api, http.MethodGet, "/api/health", nil, http.StatusOK, http.Header{}, nil)
	assertStatusAndBody(t, api, http.MethodGet, "/dashboard/trend", nil, http.StatusOK, http.Header{}, frontend)
	assertStatusAndBody(t, api, http.MethodGet, "/api/not-found", nil, http.StatusNotFound, http.Header{}, []byte("404 page not found\n"))

	now := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	event := map[string]any{"eventId": "http-e2e-1", "intersectionId": "A-101", "timestamp": now.Format(time.RFC3339), "vehicleCount": 18, "avgSpeed": 32.5, "source": "sensor"}
	created := assertJSONStatus(t, api, http.MethodPost, "/api/traffic/events", mustJSON(event), http.StatusCreated, http.Header{"Content-Type": {"application/json"}}, nil)
	if created.RequestID == "" {
		t.Fatal("created event response is missing requestId")
	}
	duplicate := assertJSONStatus(t, api, http.MethodPost, "/api/traffic/events", mustJSON(event), http.StatusOK, http.Header{"Content-Type": {"application/json"}}, nil)
	if !strings.Contains(duplicate.Message, "重复") {
		t.Fatalf("duplicate response should be explicit: %+v", duplicate)
	}
	assertJSONStatus(t, api, http.MethodPost, "/api/traffic/events", mustJSON(map[string]any{"intersectionId": "A-101", "timestamp": "invalid", "vehicleCount": 2, "avgSpeed": 20}), http.StatusBadRequest, http.Header{"Content-Type": {"application/json"}}, nil)

	start := now.Add(-45 * time.Minute).Format(time.RFC3339)
	trend := assertJSONStatus(t, api, http.MethodGet, "/api/dashboard/trend?metric=vehicles&interval=5m&intersectionId=A-101&startTime="+start+"&endTime="+time.Now().UTC().Format(time.RFC3339), nil, http.StatusOK, http.Header{}, nil)
	if !bytes.Contains(trend.Data, []byte(`"metric":"vehicles"`)) {
		t.Fatalf("trend should return the requested metric: %s", trend.Data)
	}
	ranking := assertJSONStatus(t, api, http.MethodGet, "/api/dashboard/intersections/top?limit=10", nil, http.StatusOK, http.Header{}, nil)
	if !bytes.Contains(ranking.Data, []byte(`"intersectionId":"A-101"`)) {
		t.Fatalf("ranking should contain the ingested intersection: %s", ranking.Data)
	}

	importBody, contentType := multipartRequest(t, "events.csv", "intersection_id,event_time,vehicle_count,avg_speed,source\nA-101,"+time.Now().UTC().Add(-2*time.Minute).Format(time.RFC3339)+",22,26,csv\nA-101,not-time,3,20,csv\n")
	jobResponse := assertJSONStatus(t, api, http.MethodPost, "/api/traffic/import", importBody, http.StatusAccepted, http.Header{"Content-Type": {contentType}}, nil)
	var importedJob struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(jobResponse.Data, &importedJob); err != nil || importedJob.ID == 0 {
		t.Fatalf("import job id missing: data=%s err=%v", jobResponse.Data, err)
	}
	job := waitForImportJob(t, api, importedJob.ID)
	if job.Status != "partially_failed" || job.SuccessRows != 1 || job.FailedRows != 1 || job.Progress != 100 {
		t.Fatalf("unexpected import result: %+v", job)
	}
	errorsResponse := assertJSONStatus(t, api, http.MethodGet, fmt.Sprintf("/api/admin/import-jobs/%d/errors", importedJob.ID), nil, http.StatusOK, http.Header{}, nil)
	if !bytes.Contains(errorsResponse.Data, []byte(`"rowNumber":3`)) {
		t.Fatalf("CSV failure should report its physical row: %s", errorsResponse.Data)
	}

	runResponse := assertJSONStatus(t, api, http.MethodPost, "/api/admin/aggregation-runs/run", nil, http.StatusAccepted, http.Header{}, nil)
	if !bytes.Contains(runResponse.Data, []byte(`"status":"succeeded"`)) {
		t.Fatalf("manual aggregation failed: %s", runResponse.Data)
	}
	runsResponse := assertJSONStatus(t, api, http.MethodGet, "/api/admin/aggregation-runs?page=1&pageSize=1", nil, http.StatusOK, http.Header{}, nil)
	if runsResponse.Pagination == nil || len(mustArray(t, runsResponse.Data)) != 1 {
		t.Fatalf("aggregation pagination metadata missing: %+v data=%s", runsResponse.Pagination, runsResponse.Data)
	}

	completedBucket := time.Now().UTC().Add(-10 * time.Minute).Truncate(5 * time.Minute)
	for offset := 0; offset < 3; offset++ {
		platformStore.AddEvent(storeEvent(fmt.Sprintf("alert-%d", offset), completedBucket.Add(-time.Duration(2-offset)*5*time.Minute), 80, 12))
	}
	platformStore.RunAggregation()
	alerts := platformStore.ListAlerts("all", "all")
	var targetID int
	for _, alert := range alerts {
		if alert.IntersectionID == "B-118" && alert.Status != "resolved" {
			targetID = alert.ID
			break
		}
	}
	if targetID == 0 {
		t.Fatalf("expected an alert from the low-speed rule: %+v", alerts)
	}
	assertJSONStatus(t, api, http.MethodPatch, fmt.Sprintf("/api/alerts/%d/acknowledge", targetID), mustJSON(map[string]string{"operator": "测试员", "comment": "已通知现场"}), http.StatusOK, http.Header{"Content-Type": {"application/json"}}, nil)
	assertJSONStatus(t, api, http.MethodPatch, fmt.Sprintf("/api/alerts/%d/resolve", targetID), mustJSON(map[string]string{"operator": "测试员", "comment": "现场已恢复"}), http.StatusOK, http.Header{"Content-Type": {"application/json"}}, nil)
	history := assertJSONStatus(t, api, http.MethodGet, "/api/admin/alerts/history", nil, http.StatusOK, http.Header{}, nil)
	if targetID == 0 || !bytes.Contains(history.Data, []byte("现场已恢复")) {
		t.Fatalf("alert comment was not persisted in history: %s", history.Data)
	}
	status := assertJSONStatus(t, api, http.MethodGet, "/api/admin/data-status", nil, http.StatusOK, http.Header{}, nil)
	if !bytes.Contains(status.Data, []byte(`"demoEnabled":false`)) || !bytes.Contains(status.Data, []byte(`"eventRejected":1`)) {
		t.Fatalf("runtime status is missing real-data or rejection metrics: %s", status.Data)
	}
}

func TestNormalizedExternalSourceSyncPersistsAndReportsOutcomes(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	platformStore, err := store.Open(t.TempDir()+"/external-e2e.db", "")
	if err != nil {
		t.Fatal(err)
	}
	var requests int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"events":[` +
			`{"eventId":"upstream-1","intersectionId":"A-101","timestamp":"` + time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `","vehicleCount":16,"avgSpeed":28.5},` +
			`{"eventId":"unknown-1","intersectionId":"X-999","timestamp":"` + time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `","vehicleCount":8,"avgSpeed":17.0}` +
			`]}`))
	}))
	defer upstream.Close()
	client, err := source.New(source.Config{Enabled: true, Kind: "normalized-events", URL: upstream.URL, Name: "test-upstream", Timeout: time.Second, Interval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		syncTrafficSource(ctx, platformStore, client)
		cancel()
	}
	status := client.Status()
	if requests != 2 {
		t.Fatalf("upstream requests = %d, want 2", requests)
	}
	if status.RecordsObserved != 2 || status.RecordsInserted != 1 || status.RecordsDuplicate != 1 || status.RecordsRejected != 2 {
		t.Fatalf("unexpected source outcome counts: %+v", status)
	}
	if status.Healthy || !strings.Contains(status.LastError, "mapping is missing") {
		t.Fatalf("unmapped events must degrade source health: %+v", status)
	}
	dataStatus := platformStore.DataStatus()
	if dataStatus.TotalEvents != 1 || dataStatus.EventRejected != 2 {
		t.Fatalf("unexpected persisted/rejected totals: %+v", dataStatus)
	}
	if len(dataStatus.DataSources) != 1 || dataStatus.DataSources[0].Name != "test-upstream" || dataStatus.DataSources[0].EventCount != 1 {
		t.Fatal("normalized upstream event was not persisted under its source")
	}
	platformStore.SetExternalSources([]model.ExternalSourceStatus{externalSourceStatus(status)})
	response := assertJSONStatus(t, newTestAPI(platformStore), http.MethodGet, "/api/admin/data-status", nil, http.StatusOK, http.Header{}, nil)
	var apiStatus model.DataStatus
	if err := json.Unmarshal(response.Data, &apiStatus); err != nil {
		t.Fatal(err)
	}
	if len(apiStatus.ExternalSources) != 1 || apiStatus.ExternalSources[0].RecordsInserted != 1 || apiStatus.ExternalSources[0].RecordsRejected != 2 || apiStatus.ExternalSources[0].Healthy {
		t.Fatalf("source counts were not exposed by status API: %s", response.Data)
	}
}

func TestExternalSourceSchedulePreservesDisabledStatusAndCancels(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	platformStore := store.New()
	platformStore.SetExternalSources([]model.ExternalSourceStatus{
		{Name: "broken-source", Kind: "normalized-events", Enabled: true, Configured: false, LastError: "missing URL"},
		{Name: "data-gov-sg-camera", Kind: "camera-metadata", Enabled: false},
	})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"events":[]}`)) }))
	defer upstream.Close()
	client, err := source.New(source.Config{Enabled: true, Kind: "normalized-events", URL: upstream.URL, Name: "working-source", Timeout: time.Second, Interval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runExternalSourceScheduleContext(ctx, platformStore, client, nil, nil); close(done) }()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !client.Status().Healthy {
		time.Sleep(time.Millisecond * 5)
	}
	if !client.Status().Healthy {
		cancel()
		t.Fatal("scheduled source did not complete initial poll")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("schedule did not stop after context cancellation")
	}
	statuses := platformStore.DataStatus().ExternalSources
	seen := map[string]model.ExternalSourceStatus{}
	for _, status := range statuses {
		seen[status.Name] = status
	}
	if seen["broken-source"].LastError != "missing URL" || seen["data-gov-sg-camera"].Enabled || !seen["working-source"].Healthy {
		t.Fatalf("source status overwritten or missing: %+v", statuses)
	}
}

func TestInitialExternalSourcesRetainsConfigurationErrorWithOtherProviders(t *testing.T) {
	config := source.Config{Enabled: true, Kind: "normalized-events", Name: "broken-source"}
	_, err := source.New(config)
	if err == nil {
		t.Fatal("missing URL should fail configuration")
	}
	cameras := source.NewDataGovSGCameraClient()
	statuses := initialExternalSourceStatuses(config, nil, err, cameras, nil)
	if len(statuses) != 3 || statuses[0].LastError == "" || statuses[0].Configured || !statuses[0].Enabled || !statuses[1].Enabled || statuses[2].Enabled {
		t.Fatalf("unexpected initial statuses: %+v", statuses)
	}
}

func TestExternalSourcesPollIndependentlyAndCancelInFlight(t *testing.T) {
	t.Setenv("DEMO_DATA", "false")
	platformStore := store.New()
	cameraStarted := make(chan struct{})
	cameraUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(cameraStarted)
		<-r.Context().Done()
	}))
	defer cameraUpstream.Close()
	trafficUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"events":[]}`)) }))
	defer trafficUpstream.Close()
	client, err := source.New(source.Config{Enabled: true, URL: trafficUpstream.URL, Interval: time.Hour, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	cameras := source.NewDataGovSGCameraClient()
	cameras.URL = cameraUpstream.URL
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { runExternalSourceScheduleContext(ctx, platformStore, client, cameras, nil); close(done) }()
	select {
	case <-cameraStarted:
	case <-time.After(time.Second):
		t.Fatal("camera source did not start")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !client.Status().Healthy {
		time.Sleep(5 * time.Millisecond)
	}
	if !client.Status().Healthy {
		t.Fatal("slow camera request blocked normalized source")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancellation did not stop in-flight source request")
	}
}

func newTestAPI(platformStore *store.Store) http.Handler {
	return newHandler(platformStore)
}

func assertStatusAndBody(t *testing.T, handler http.Handler, method, path string, body []byte, status int, headers http.Header, expected []byte) {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	for key, values := range headers {
		request.Header[key] = values
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != status {
		t.Fatalf("%s %s: expected %d got %d body=%s", method, path, status, recorder.Code, recorder.Body.String())
	}
	if !bytes.Equal(recorder.Body.Bytes(), expected) {
		t.Fatalf("%s %s body mismatch: expected %q got %q", method, path, expected, recorder.Body.String())
	}
}

func assertJSONStatus(t *testing.T, handler http.Handler, method, path string, body []byte, status int, headers http.Header, expectHTML []byte) responseEnvelope {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	for key, values := range headers {
		request.Header[key] = values
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != status {
		t.Fatalf("%s %s: expected %d got %d body=%s", method, path, status, recorder.Code, recorder.Body.String())
	}
	if expectHTML != nil {
		if !bytes.Equal(recorder.Body.Bytes(), expectHTML) {
			t.Fatalf("frontend fallback mismatch: %q", recorder.Body.String())
		}
		return responseEnvelope{}
	}
	var response responseEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("%s %s returned invalid JSON: %v body=%s", method, path, err, recorder.Body.String())
	}
	if response.RequestID == "" {
		t.Fatalf("%s %s response is missing requestId", method, path)
	}
	return response
}

func multipartRequest(t *testing.T, filename, content string) ([]byte, string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, content)
	_ = writer.Close()
	return buffer.Bytes(), writer.FormDataContentType()
}

func waitForImportJob(t *testing.T, api http.Handler, id int) jobResponse {
	t.Helper()
	for attempt := 0; attempt < 50; attempt++ {
		response := assertJSONStatus(t, api, http.MethodGet, fmt.Sprintf("/api/admin/import-jobs/%d", id), nil, http.StatusOK, http.Header{}, nil)
		var job jobResponse
		if err := json.Unmarshal(response.Data, &job); err != nil {
			t.Fatal(err)
		}
		if job.Status != "running" && job.Status != "pending" {
			return job
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("import did not finish")
	return jobResponse{}
}

func mustArray(t *testing.T, raw json.RawMessage) []json.RawMessage {
	t.Helper()
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("expected array: %v raw=%s", err, raw)
	}
	return items
}

func mustJSON(value any) []byte {
	data, _ := json.Marshal(value)
	return data
}

func targetAlertStatus(platformStore *store.Store, id int) string {
	for _, alert := range platformStore.ListAlerts("all", "all") {
		if alert.ID == id {
			return alert.Status
		}
	}
	return ""
}

func storeEvent(id string, when time.Time, vehicles int, speed float64) model.Event {
	return model.Event{ID: id, IntersectionID: "B-118", EventTime: when, VehicleCount: vehicles, AvgSpeed: speed, Source: "sensor-" + id}
}

type jobResponse struct {
	ID          int    `json:"id"`
	Status      string `json:"status"`
	SuccessRows int    `json:"successRows"`
	FailedRows  int    `json:"failedRows"`
	Progress    int    `json:"progress"`
}
