package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/robfig/cron/v3"
	"traffic-platform/internal/model"
	"traffic-platform/internal/source"
	"traffic-platform/internal/store"
)

type apiResponse struct {
	Code       any         `json:"code"`
	Message    string      `json:"message"`
	Data       any         `json:"data"`
	RequestID  string      `json:"requestId"`
	Pagination *pagination `json:"pagination,omitempty"`
}

type apiPage[T any] struct {
	Items []T `json:"items"`
}

type pagination struct {
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
	Total    int `json:"total"`
	Pages    int `json:"pages"`
}

type eventRequest struct {
	EventID        string  `json:"eventId"`
	IntersectionID string  `json:"intersectionId"`
	Timestamp      string  `json:"timestamp"`
	VehicleCount   int     `json:"vehicleCount"`
	AvgSpeed       float64 `json:"avgSpeed"`
	Source         string  `json:"source"`
}

const appVersion = "v1.0.0"

type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Hijack keeps upgraded WebSocket connections compatible with the request
// metrics wrapper. The embedded http.ResponseWriter interface does not expose
// http.Hijacker by itself.
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	return hijacker.Hijack()
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func serveFrontend(mux *http.ServeMux) string {
	root := strings.TrimSpace(os.Getenv("FRONTEND_DIR"))
	if root == "" {
		for _, candidate := range []string{"static", filepath.Join("..", "frontend", "dist")} {
			if _, err := os.Stat(filepath.Join(candidate, "index.html")); err == nil {
				root = candidate
				break
			}
		}
	}
	if root == "" {
		return ""
	}
	indexPath := filepath.Join(root, "index.html")
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		requestPath := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		if requestPath == "." || requestPath == "" {
			requestPath = "index.html"
		}
		if strings.HasPrefix(requestPath, "..") || filepath.IsAbs(requestPath) {
			http.NotFound(w, r)
			return
		}
		asset := filepath.Join(root, requestPath)
		if info, err := os.Stat(asset); err == nil && !info.IsDir() {
			http.ServeFile(w, r, asset)
			return
		}
		if strings.Contains(filepath.Base(requestPath), ".") {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, indexPath)
	})
	return root
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(data)
}

func main() {
	digitrafficConfig := source.DigitrafficConfigFromEnv()
	if digitrafficConfig.Enabled {
		_ = os.Setenv("DEMO_DATA", "false")
		_ = os.Setenv("TRAFFIC_ACTIVE_SOURCE", digitrafficConfig.SourceName)
	}
	statePath := os.Getenv("STATE_PATH")
	if statePath == "" {
		statePath = filepath.Join("data", "state.db")
	}
	s, err := store.Open(statePath, os.Getenv("DATABASE_URL"))
	if err != nil {
		panic(err)
	}
	// GenerateDemoEvents is a no-op when a real source is active; it remains
	// here only for local demo mode compatibility.
	s.GenerateDemoEvents(time.Now().UTC())
	go runAggregationSchedule(s, time.Minute)
	trafficConfig := source.ConfigFromEnv()
	trafficClient, trafficErr := source.New(trafficConfig)
	if trafficErr != nil {
		trafficClient = nil
	}
	var cameraClient *source.CameraClient
	if isEnvTrue("TRAFFIC_CAMERA_SOURCE_ENABLED") {
		cameraClient = source.NewDataGovSGCameraClient()
	}
	weathercamConfig := source.WeathercamConfigFromEnv()
	var weathercamClient *source.WeathercamClient
	if weathercamConfig.Enabled {
		weathercamClient, _ = source.NewDigitrafficWeathercamClient(weathercamConfig)
	}
	replayConfig := source.WeathercamReplayConfigFromEnv()
	var weathercamReplay *source.WeathercamReplay
	if replayConfig.Enabled {
		weathercamReplay, _ = source.NewWeathercamReplay(replayConfig)
	}
	var hangzhouClient *source.HangzhouCongestionClient
	s.SetExternalSources(initialExternalSourceStatusesWithWeathercam(trafficConfig, trafficClient, trafficErr, cameraClient, weathercamClient, hangzhouClient))
	digitraffic, digitrafficErr := source.NewDigitrafficClient(digitrafficConfig)
	if digitrafficErr != nil {
		s.UpsertExternalSource(model.ExternalSourceStatus{Name: digitrafficConfig.SourceName, Kind: "digitraffic-tms", Enabled: true, LastError: digitrafficErr.Error()})
	} else if digitraffic != nil {
		s.UpsertExternalSource(externalSourceStatus(digitraffic.Status()))
		go pollSourceAtInterval(context.Background(), digitraffic.Config().Interval, func() { syncDigitraffic(context.Background(), s, digitraffic) })
		if isEnvTrue("DIGITRAFFIC_HISTORY_ENABLED") {
			go runDigitrafficHistory(context.Background(), s, digitraffic)
		}
	}
	go runExternalSourceSchedule(s, trafficClient, cameraClient, weathercamClient, hangzhouClient)
	if err := serve(s, cameraClient, weathercamClient, hangzhouClient, digitraffic, weathercamReplay); err != nil {
		panic(err)
	}
}

func serve(s *store.Store, cameraClient *source.CameraClient, weathercamClient *source.WeathercamClient, hangzhouClient *source.HangzhouCongestionClient, digitraffic *source.DigitrafficClient, replay ...*source.WeathercamReplay) error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	listenAddr := os.Getenv("LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = ":" + port
	}
	var weathercamReplay *source.WeathercamReplay
	if len(replay) > 0 {
		weathercamReplay = replay[0]
	}
	server := &http.Server{Addr: listenAddr, Handler: newHandlerWithWeathercamReplaySources(s, cameraClient, weathercamClient, weathercamReplay, hangzhouClient, digitraffic)}
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func newHandler(s *store.Store, cameraClient ...*source.CameraClient) http.Handler {
	var cameras *source.CameraClient
	if len(cameraClient) > 0 {
		cameras = cameraClient[0]
	}
	return newHandlerWithSources(s, cameras, nil)
}

func newHandlerWithSources(s *store.Store, cameras *source.CameraClient, hangzhou *source.HangzhouCongestionClient, providers ...*source.DigitrafficClient) http.Handler {
	return newHandlerWithWeathercamSources(s, cameras, nil, hangzhou, providers...)
}

func newHandlerWithWeathercamSources(s *store.Store, cameras *source.CameraClient, weathercam *source.WeathercamClient, hangzhou *source.HangzhouCongestionClient, providers ...*source.DigitrafficClient) http.Handler {
	return newHandlerWithWeathercamReplaySources(s, cameras, weathercam, nil, hangzhou, providers...)
}

func newHandlerWithWeathercamReplaySources(s *store.Store, cameras *source.CameraClient, weathercam *source.WeathercamClient, replay *source.WeathercamReplay, hangzhou *source.HangzhouCongestionClient, providers ...*source.DigitrafficClient) http.Handler {
	mux := http.NewServeMux()
	var digitraffic *source.DigitrafficClient
	if len(providers) > 0 {
		digitraffic = providers[0]
	}
	refreshSourceStatus := func() {
		if digitraffic != nil {
			s.UpsertExternalSource(externalSourceStatus(digitraffic.Status()))
		}
	}
	mux.HandleFunc("GET /api/traffic/digitraffic", func(w http.ResponseWriter, r *http.Request) {
		if digitraffic == nil {
			status := model.ExternalSourceStatus{Name: source.DigitrafficSourceName, Kind: "digitraffic-tms"}
			for _, item := range s.DataStatus().ExternalSources {
				if item.Kind == "digitraffic-tms" {
					status = item
				}
			}
			respond(w, r, http.StatusOK, "数据源尚未启用或配置异常", map[string]any{"status": status, "snapshot": source.DigitrafficSnapshot{Stations: []source.DigitrafficStation{}, Events: []source.DigitrafficEvent{}}, "semantics": "Fintraffic / digitraffic.fi · CC BY 4.0"})
			return
		}
		refreshSourceStatus()
		respond(w, r, http.StatusOK, "success", map[string]any{"status": digitraffic.Status(), "snapshot": digitraffic.Snapshot(), "semantics": "Fintraffic / digitraffic.fi，CC BY 4.0。固定5分钟车辆数由官方流率（辆/小时）÷12折算并取整；速度单位km/h；平台拥堵分数由规则推算，非官方指数。"})
	})
	if serveFrontend(mux) == "" {
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		})
	}
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		refreshSourceStatus()
		status := s.DataStatus()
		state := "ok"
		if status.PersistenceError != "" {
			state = "degraded"
		}
		respond(w, r, http.StatusOK, "success", map[string]any{"status": state, "service": "traffic-platform-api", "version": appVersion, "time": time.Now().UTC(), "storage": status})
	})
	mux.HandleFunc("GET /api/admin/data-status", func(w http.ResponseWriter, r *http.Request) {
		refreshSourceStatus()
		respond(w, r, http.StatusOK, "success", s.DataStatus())
	})
	exportEvents := func(w http.ResponseWriter, r *http.Request) {
		start, err := queryTime(r, "startTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		end, err := queryTime(r, "endTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		if start != nil && end != nil && !end.After(*start) {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME_RANGE", "endTime 必须晚于 startTime")
			return
		}

		filename := "traffic-events.csv"
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		w.WriteHeader(http.StatusOK)
		// UTF-8 BOM lets spreadsheet applications recognize Chinese text without
		// changing the wire format consumed by normal CSV readers.
		_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
		writer := csv.NewWriter(w)
		_ = writer.Write([]string{"event_id", "intersection_id", "event_time", "vehicle_count", "avg_speed", "source"})
		for _, event := range s.ExportEvents(r.URL.Query().Get("source"), start, end) {
			_ = writer.Write([]string{
				safeCSVCell(event.ID),
				safeCSVCell(event.IntersectionID),
				event.EventTime.UTC().Format(time.RFC3339),
				strconv.Itoa(event.VehicleCount),
				strconv.FormatFloat(event.AvgSpeed, 'f', -1, 64),
				safeCSVCell(event.Source),
			})
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return
		}
	}
	mux.HandleFunc("GET /api/traffic/export.csv", exportEvents)
	mux.HandleFunc("GET /api/admin/export.csv", exportEvents)
	mux.HandleFunc("GET /api/traffic/cameras", func(w http.ResponseWriter, r *http.Request) {
		if cameras == nil {
			respond(w, r, http.StatusOK, "摄像头元数据源未启用", map[string]any{"status": map[string]any{"name": "data-gov-sg-camera", "kind": "camera-metadata", "configured": false, "enabled": false, "healthy": false, "recordsObserved": 0}, "snapshot": map[string]any{"cameras": []any{}}})
			return
		}
		respond(w, r, http.StatusOK, "success", map[string]any{"status": cameras.Status(), "snapshot": cameras.Snapshot()})
	})
	mux.HandleFunc("GET /api/traffic/weathercams", func(w http.ResponseWriter, r *http.Request) {
		if weathercam == nil {
			status := model.ExternalSourceStatus{Name: source.DigitrafficWeathercamSourceName, Kind: "digitraffic-weathercam", Configured: false, Enabled: false}
			for _, item := range s.DataStatus().ExternalSources {
				if item.Kind == "digitraffic-weathercam" {
					status = item
				}
			}
			respond(w, r, http.StatusOK, "Digitraffic 监控源未启用", map[string]any{"status": status, "snapshot": source.WeathercamSnapshot{SourceName: source.DigitrafficWeathercamSourceName, Cameras: []source.WeathercamObservation{}}})
			return
		}
		respond(w, r, http.StatusOK, "success", map[string]any{"status": weathercam.Status(), "snapshot": weathercam.Snapshot(), "semantics": "Fintraffic / digitraffic.fi · CC BY 4.0。画面用于现场观测，不从图片推断车辆数或速度。"})
	})
	mux.HandleFunc("GET /api/traffic/weathercams/stream", func(w http.ResponseWriter, r *http.Request) {
		streamWeathercamWithReplay(w, r, weathercam, replay)
	})
	mux.HandleFunc("GET /api/traffic/weathercams/replay", func(w http.ResponseWriter, r *http.Request) {
		serveWeathercamReplay(w, r, replay)
	})
	mux.HandleFunc("GET /api/traffic/hangzhou-congestion", func(w http.ResponseWriter, r *http.Request) {
		if hangzhou == nil {
			respond(w, r, http.StatusOK, "杭州拥堵指数源未启用", map[string]any{"status": map[string]any{"name": "hangzhou-city-congestion-index", "kind": "city-congestion-index", "configured": false, "enabled": false, "healthy": false, "recordsObserved": 0}, "snapshot": map[string]any{"items": []any{}}})
			return
		}
		respond(w, r, http.StatusOK, "success", map[string]any{"status": hangzhou.Status(), "snapshot": hangzhou.Snapshot(), "semantics": "杭州官方城市拥堵指数；不包含车辆数、平均速度或内部路口 ID"})
	})
	mux.HandleFunc("GET /api/dashboard/overview", func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, http.StatusOK, "success", s.OverviewFiltered(strings.TrimSpace(r.URL.Query().Get("region"))))
	})
	mux.HandleFunc("GET /api/dashboard/regions", func(w http.ResponseWriter, r *http.Request) {
		regionSet := make(map[string]struct{})
		regions := make([]string, 0)
		addRegion := func(value string) {
			value = strings.TrimSpace(value)
			if value == "" {
				return
			}
			key := strings.ToLower(value)
			if _, exists := regionSet[key]; exists {
				return
			}
			regionSet[key] = struct{}{}
			regions = append(regions, value)
		}
		for _, value := range s.Regions() {
			addRegion(value)
		}
		if weathercam != nil {
			for _, camera := range weathercam.Snapshot().Cameras {
				addRegion(camera.Municipality)
				if strings.TrimSpace(camera.Municipality) == "" {
					addRegion(camera.Region)
				}
			}
		}
		sort.Strings(regions)
		respond(w, r, http.StatusOK, "success", map[string]any{"regions": regions})
	})
	mux.HandleFunc("GET /api/dashboard/trend", func(w http.ResponseWriter, r *http.Request) {
		start, err := queryTime(r, "startTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		end, err := queryTime(r, "endTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		if start != nil && end != nil && !end.After(*start) {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME_RANGE", "endTime 必须晚于 startTime")
			return
		}
		intersectionID := strings.TrimSpace(r.URL.Query().Get("intersectionId"))
		region := strings.TrimSpace(r.URL.Query().Get("region"))
		if intersectionID != "" && !s.HasIntersection(intersectionID) {
			respondError(w, r, http.StatusBadRequest, "UNKNOWN_INTERSECTION", "intersectionId 不存在于监测路口")
			return
		}
		respond(w, r, http.StatusOK, "success", s.TrendFiltered(model.TrendQuery{Range: r.URL.Query().Get("range"), Metric: r.URL.Query().Get("metric"), Interval: r.URL.Query().Get("interval"), IntersectionID: intersectionID, Region: region, StartTime: start, EndTime: end}))
	})
	mux.HandleFunc("GET /api/dashboard/intersections/top", func(w http.ResponseWriter, r *http.Request) {
		start, err := queryTime(r, "startTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		end, err := queryTime(r, "endTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		if start != nil && end != nil && !end.After(*start) {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME_RANGE", "endTime 必须晚于 startTime")
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit > 100 {
			limit = 100
		}
		respond(w, r, http.StatusOK, "success", s.TopIntersectionsFiltered(limit, start, end, strings.TrimSpace(r.URL.Query().Get("region"))))
	})

	mux.HandleFunc("GET /api/alerts", func(w http.ResponseWriter, r *http.Request) {
		start, err := queryTime(r, "startTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		end, err := queryTime(r, "endTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		if start != nil && end != nil && !end.After(*start) {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME_RANGE", "endTime 必须晚于 startTime")
			return
		}
		items := s.ListAlertsFiltered(r.URL.Query().Get("level"), r.URL.Query().Get("status"), start, end, strings.TrimSpace(r.URL.Query().Get("region")))
		respondPaged(w, r, items, "page", "pageSize")
	})
	mux.HandleFunc("PATCH /api/alerts/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) != 4 {
			respondError(w, r, http.StatusNotFound, "NOT_FOUND", "告警接口不存在")
			return
		}
		id, err := strconv.Atoi(parts[2])
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_ID", "告警 ID 无效")
			return
		}
		status := map[string]string{"acknowledge": "acknowledged", "resolve": "resolved"}[parts[3]]
		if status == "" {
			respondError(w, r, http.StatusNotFound, "NOT_FOUND", "告警操作不存在")
			return
		}
		var action model.AlertAction
		if r.ContentLength > 0 {
			if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&action); err != nil {
				respondError(w, r, http.StatusBadRequest, "INVALID_BODY", "处理信息格式不正确")
				return
			}
		}
		action.Operator = strings.TrimSpace(action.Operator)
		action.Comment = strings.TrimSpace(action.Comment)
		if len(action.Operator) > 80 || len(action.Comment) > 500 {
			respondError(w, r, http.StatusBadRequest, "INVALID_ACTION", "操作人不超过 80 字，备注不超过 500 字")
			return
		}
		alert, updateErr := s.UpdateAlertAction(id, status, action)
		if updateErr != nil {
			code := http.StatusConflict
			if strings.Contains(updateErr.Error(), "不存在") {
				code = http.StatusNotFound
			}
			respondError(w, r, code, "ALERT_STATE_ERROR", updateErr.Error())
			return
		}
		respond(w, r, http.StatusOK, "告警状态已更新", alert)
	})

	mux.HandleFunc("POST /api/traffic/events", func(w http.ResponseWriter, r *http.Request) {
		var request eventRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.IntersectionID == "" || request.Timestamp == "" || request.VehicleCount < 0 || request.AvgSpeed < 0 {
			s.RecordRejectedEvent()
			respondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "请求参数不完整或格式不正确")
			return
		}
		timestamp, err := time.Parse(time.RFC3339, request.Timestamp)
		if err != nil {
			s.RecordRejectedEvent()
			respondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "timestamp 必须是 RFC3339 时间")
			return
		}
		if !s.HasIntersection(request.IntersectionID) {
			s.RecordRejectedEvent()
			respondError(w, r, http.StatusBadRequest, "UNKNOWN_INTERSECTION", "intersectionId 不存在于监测路口")
			return
		}
		if timestamp.After(time.Now().UTC().Add(5 * time.Minute)) {
			s.RecordRejectedEvent()
			respondError(w, r, http.StatusBadRequest, "INVALID_TIMESTAMP", "timestamp 不能晚于当前时间 5 分钟")
			return
		}
		event, inserted := s.AddEvent(model.Event{ID: request.EventID, IntersectionID: request.IntersectionID, EventTime: timestamp, VehicleCount: request.VehicleCount, AvgSpeed: request.AvgSpeed, Source: request.Source})
		if !inserted {
			respond(w, r, http.StatusOK, "重复事件已忽略，返回原事件", event)
			return
		}
		respond(w, r, http.StatusCreated, "交通事件已接入", event)
	})

	mux.HandleFunc("POST /api/traffic/import", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
		file, header, err := r.FormFile("file")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_FILE", "请上传不超过 20 MB 的 CSV 文件")
			return
		}
		defer file.Close()
		temp, err := os.CreateTemp("", "traffic-import-*.csv")
		if err != nil {
			respondError(w, r, http.StatusInternalServerError, "TEMP_FILE_ERROR", "无法创建导入临时文件")
			return
		}
		tempPath := temp.Name()
		copyErr := func() error {
			defer temp.Close()
			_, err := io.Copy(temp, file)
			return err
		}()
		if copyErr != nil {
			_ = os.Remove(tempPath)
			respondError(w, r, http.StatusBadRequest, "INVALID_FILE", "CSV 文件读取失败")
			return
		}
		job := s.StartImport(header.Filename)
		go func(path string) {
			defer os.Remove(path)
			stream, openErr := os.Open(path)
			if openErr != nil {
				s.FailImport(job.ID, "导入临时文件无法打开")
				return
			}
			defer stream.Close()
			s.ImportCSV(job.ID, stream)
		}(tempPath)
		respond(w, r, http.StatusAccepted, "导入任务已创建", job)
	})

	mux.HandleFunc("GET /api/admin/import-jobs", func(w http.ResponseWriter, r *http.Request) {
		start, err := queryTime(r, "startTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		end, err := queryTime(r, "endTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		respondPaged(w, r, s.ImportJobsFiltered(r.URL.Query().Get("status"), start, end), "page", "pageSize")
	})
	mux.HandleFunc("GET /api/admin/import-jobs/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/import-jobs/"), "/"), "/")
		id, _ := strconv.Atoi(parts[0])
		if len(parts) == 2 && parts[1] == "errors" {
			errors, ok := s.ImportErrors(id)
			if !ok {
				respondError(w, r, http.StatusNotFound, "NOT_FOUND", "导入任务不存在")
				return
			}
			respond(w, r, http.StatusOK, "success", errors)
			return
		}
		job, ok := s.ImportJob(id)
		if !ok {
			respondError(w, r, http.StatusNotFound, "NOT_FOUND", "导入任务不存在")
			return
		}
		respond(w, r, http.StatusOK, "success", job)
	})
	mux.HandleFunc("GET /api/admin/aggregation-runs", func(w http.ResponseWriter, r *http.Request) {
		start, err := queryTime(r, "startTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		end, err := queryTime(r, "endTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		respondPaged(w, r, s.RunsFiltered(strings.TrimSpace(r.URL.Query().Get("taskName")), r.URL.Query().Get("status"), start, end), "page", "pageSize")
	})
	mux.HandleFunc("POST /api/admin/aggregation-runs/run", func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, http.StatusAccepted, "聚合任务已执行", s.RunAggregation())
	})
	mux.HandleFunc("GET /api/admin/alerts/history", func(w http.ResponseWriter, r *http.Request) {
		start, err := queryTime(r, "startTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		end, err := queryTime(r, "endTime")
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "INVALID_TIME", err.Error())
			return
		}
		respondPaged(w, r, s.HistoriesFiltered(start, end), "page", "pageSize")
	})

	return withRequestID(withCORS(withMetrics(s, mux)))
}

var weathercamUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		return err == nil && u.Host == r.Host
	},
}

func streamWeathercam(w http.ResponseWriter, r *http.Request, client *source.WeathercamClient) {
	streamWeathercamWithReplay(w, r, client, nil)
}

func streamWeathercamWithReplay(w http.ResponseWriter, r *http.Request, client *source.WeathercamClient, replay *source.WeathercamReplay) {
	if client == nil {
		http.Error(w, "weathercam source is not enabled", http.StatusServiceUnavailable)
		return
	}
	stationID := strings.TrimSpace(r.URL.Query().Get("stationId"))
	presetID := strings.TrimSpace(r.URL.Query().Get("presetId"))
	if stationID == "" || presetID == "" {
		http.Error(w, "stationId and presetId are required", http.StatusBadRequest)
		return
	}
	available := false
	for _, item := range client.Snapshot().Cameras {
		if item.StationID == stationID && item.PresetID == presetID {
			available = true
			break
		}
	}
	if !available {
		http.Error(w, "weathercam preset is not available", http.StatusNotFound)
		return
	}
	conn, err := weathercamUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(1024)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, readErr := conn.ReadMessage(); readErr != nil {
				return
			}
		}
	}()

	interval := client.Config().StreamInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	sendFrame := func() bool {
		ctx, cancel := context.WithTimeout(r.Context(), client.Config().Timeout)
		frame, observedAt, fetchErr := client.FetchFrame(ctx, stationID, presetID)
		cancel()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if fetchErr != nil {
			return conn.WriteJSON(map[string]any{"type": "error", "message": fetchErr.Error()}) == nil
		}
		if err := conn.WriteJSON(map[string]any{"type": "frame", "stationId": stationID, "presetId": presetID, "observedAt": observedAt, "contentType": "image/jpeg", "transport": "websocket-latest-snapshot"}); err != nil {
			return false
		}
		if replay != nil {
			// Recording is best effort: a disk or permission failure should not
			// interrupt the live latest-snapshot stream.
			_ = replay.Record(stationID, presetID, frame, observedAt)
		}
		return conn.WriteMessage(websocket.BinaryMessage, frame) == nil
	}
	if !sendFrame() {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !sendFrame() {
				return
			}
		}
	}
}

func serveWeathercamReplay(w http.ResponseWriter, r *http.Request, replay *source.WeathercamReplay) {
	if replay == nil {
		respondError(w, r, http.StatusNotImplemented, "REPLAY_DISABLED", "延迟回放未启用")
		return
	}
	stationID := strings.TrimSpace(r.URL.Query().Get("stationId"))
	presetID := strings.TrimSpace(r.URL.Query().Get("presetId"))
	if stationID == "" || presetID == "" {
		respondError(w, r, http.StatusBadRequest, "INVALID_CAMERA", "stationId 和 presetId 为必填项")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	path, frameCount, err := replay.BuildMP4(ctx, stationID, presetID)
	if err != nil {
		status := http.StatusUnprocessableEntity
		code := "REPLAY_UNAVAILABLE"
		if strings.Contains(strings.ToLower(err.Error()), "ffmpeg") {
			status = http.StatusServiceUnavailable
			code = "REPLAY_ENCODER_UNAVAILABLE"
		}
		respondError(w, r, status, code, err.Error())
		return
	}
	defer os.Remove(path)
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", "inline; filename=weathercam-replay.mp4")
	w.Header().Set("X-Weathercam-Replay-Frames", strconv.Itoa(frameCount))
	http.ServeFile(w, r, path)
}

func aggregateOnce(s *store.Store, now time.Time) {
	s.GenerateDemoEvents(now.UTC())
	s.RunAggregation()
}

func runAggregationSchedule(s *store.Store, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	scheduler := cron.New(cron.WithLocation(time.UTC))
	_, err := scheduler.AddFunc("@every "+interval.String(), func() { aggregateOnce(s, time.Now()) })
	if err != nil {
		panic(err)
	}
	scheduler.Start()
}

func runExternalSourceSchedule(s *store.Store, trafficClient *source.Client, cameraClient *source.CameraClient, weathercam *source.WeathercamClient, hangzhouClient *source.HangzhouCongestionClient) {
	runExternalSourceScheduleContextWithWeathercam(context.Background(), s, trafficClient, cameraClient, weathercam, hangzhouClient)
}

func initialExternalSourceStatuses(cfg source.Config, trafficClient *source.Client, trafficErr error, cameras *source.CameraClient, hangzhou *source.HangzhouCongestionClient) []model.ExternalSourceStatus {
	statuses := initialExternalSourceStatusesWithWeathercam(cfg, trafficClient, trafficErr, cameras, nil, hangzhou)
	filtered := statuses[:0]
	for _, status := range statuses {
		if status.Kind == "digitraffic-weathercam" {
			continue
		}
		filtered = append(filtered, status)
	}
	return filtered
}

func initialExternalSourceStatusesWithWeathercam(cfg source.Config, trafficClient *source.Client, trafficErr error, cameras *source.CameraClient, weathercam *source.WeathercamClient, hangzhou *source.HangzhouCongestionClient) []model.ExternalSourceStatus {
	name, kind := cfg.Name, cfg.Kind
	if name == "" {
		name = "external-normalized-events"
	}
	if kind == "" {
		kind = "normalized-events"
	}
	trafficStatus := model.ExternalSourceStatus{Name: name, Kind: kind, Enabled: cfg.Enabled}
	if trafficClient != nil {
		trafficStatus = externalSourceStatus(trafficClient.Status())
	}
	if trafficErr != nil {
		trafficStatus.Healthy = false
		trafficStatus.Configured = false
		trafficStatus.LastError = trafficErr.Error()
	}
	statuses := []model.ExternalSourceStatus{trafficStatus}
	if cameras != nil {
		statuses = append(statuses, externalSourceStatus(cameras.Status()))
	} else {
		statuses = append(statuses, model.ExternalSourceStatus{Name: "data-gov-sg-camera", Kind: "camera-metadata"})
	}
	if weathercam != nil {
		statuses = append(statuses, externalSourceStatus(weathercam.Status()))
	} else {
		statuses = append(statuses, model.ExternalSourceStatus{Name: source.DigitrafficWeathercamSourceName, Kind: "digitraffic-weathercam"})
	}
	if hangzhou != nil {
		statuses = append(statuses, externalSourceStatus(hangzhou.Status()))
	} else {
		statuses = append(statuses, model.ExternalSourceStatus{Name: "hangzhou-city-congestion-index", Kind: "city-congestion-index"})
	}
	return statuses
}

// runExternalSourceScheduleContext performs the initial sync immediately and
// then polls each configured provider at its own cadence. It is context aware
// so tests and graceful shutdowns can stop the loop without leaking tickers.
func runExternalSourceScheduleContext(ctx context.Context, s *store.Store, trafficClient *source.Client, cameraClient *source.CameraClient, hangzhouClient *source.HangzhouCongestionClient) {
	runExternalSourceScheduleContextWithWeathercam(ctx, s, trafficClient, cameraClient, nil, hangzhouClient)
}

func runExternalSourceScheduleContextWithWeathercam(ctx context.Context, s *store.Store, trafficClient *source.Client, cameraClient *source.CameraClient, weathercam *source.WeathercamClient, hangzhouClient *source.HangzhouCongestionClient) {
	if trafficClient == nil && cameraClient == nil && weathercam == nil && hangzhouClient == nil {
		return
	}
	var statusMu sync.Mutex
	updateStatus := func() {
		statusMu.Lock()
		defer statusMu.Unlock()
		// Preserve disabled/configuration-error entries established during boot;
		// a successful poll of another source must not erase them.
		upsert := func(value model.ExternalSourceStatus) {
			s.UpsertExternalSource(value)
		}
		if trafficClient != nil {
			upsert(externalSourceStatus(trafficClient.Status()))
		}
		if cameraClient != nil {
			upsert(externalSourceStatus(cameraClient.Status()))
		}
		if weathercam != nil {
			upsert(externalSourceStatus(weathercam.Status()))
		}
		if hangzhouClient != nil {
			upsert(externalSourceStatus(hangzhouClient.Status()))
		}
	}
	pollTraffic := func() {
		if trafficClient == nil {
			return
		}
		syncTrafficSource(ctx, s, trafficClient)
		updateStatus()
	}
	pollCamera := func() {
		if cameraClient == nil {
			return
		}
		pollCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, _ = cameraClient.Sync(pollCtx)
		cancel()
		updateStatus()
	}
	pollWeathercam := func() {
		if weathercam == nil {
			return
		}
		pollCtx, cancel := context.WithTimeout(ctx, weathercam.Config().Timeout)
		_, _ = weathercam.Sync(pollCtx)
		cancel()
		updateStatus()
	}
	pollHangzhou := func() {
		if hangzhouClient == nil {
			return
		}
		pollCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, _ = hangzhouClient.Sync(pollCtx)
		cancel()
		updateStatus()
	}
	// Separate workers prevent a slow upstream from delaying another source.
	var workers sync.WaitGroup
	startWorker := func(interval time.Duration, poll func()) {
		workers.Add(1)
		go func() { defer workers.Done(); pollSourceAtInterval(ctx, interval, poll) }()
	}
	if trafficClient != nil {
		startWorker(trafficClient.Config().Interval, pollTraffic)
	}
	if cameraClient != nil {
		startWorker(5*time.Minute, pollCamera)
	}
	if weathercam != nil {
		startWorker(weathercam.Config().Interval, pollWeathercam)
	}
	if hangzhouClient != nil {
		startWorker(10*time.Minute, pollHangzhou)
	}
	workers.Wait()
}

func pollSourceAtInterval(ctx context.Context, interval time.Duration, poll func()) {
	if interval <= 0 {
		interval = time.Minute
	}
	if ctx.Err() != nil {
		return
	}
	poll()
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if ctx.Err() != nil {
				return
			}
			poll()
			timer.Reset(interval)
		}
	}
}

func syncTrafficSource(ctx context.Context, s *store.Store, client *source.Client) {
	if client == nil || ctx.Err() != nil {
		return
	}
	pollCtx, cancel := context.WithTimeout(ctx, client.Config().Timeout)
	defer cancel()
	events, err := client.Sync(pollCtx)
	if err != nil {
		return
	}
	inserted, duplicate, rejected := 0, 0, 0
	for _, event := range events {
		if !s.HasIntersection(event.IntersectionID) {
			rejected++
			s.RecordRejectedEvent()
			continue
		}
		_, wasInserted := s.AddEvent(event)
		if wasInserted {
			inserted++
		} else {
			duplicate++
		}
	}
	client.RecordSyncResult(inserted, duplicate, rejected)
}

func externalSourceStatus(status source.Status) model.ExternalSourceStatus {
	return model.ExternalSourceStatus{Name: status.Name, Kind: status.Kind, Configured: status.Configured, Enabled: status.Enabled, Healthy: status.Healthy, LastSuccessAt: status.LastSuccessAt, LastError: status.LastError, RecordsObserved: status.RecordsObserved, RecordsInserted: status.RecordsInserted, RecordsDuplicate: status.RecordsDuplicate, RecordsRejected: status.RecordsRejected, LastAttemptAt: status.LastAttemptAt}
}

func isEnvTrue(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func withMetrics(s *store.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		s.RecordRequest(r.URL.Path, recorder.status, time.Since(started))
	})
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = "req-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r)
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Request-ID")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func respond(w http.ResponseWriter, r *http.Request, status int, message string, data any) {
	respondWithPagination(w, status, message, data, nil, nil)
}

func respondWithPagination(w http.ResponseWriter, status int, message string, data any, request *http.Request, page *pagination) {
	requestID := w.Header().Get("X-Request-ID")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResponse{Code: 0, Message: message, Data: data, RequestID: requestID, Pagination: page})
}

func respondError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	requestID := w.Header().Get("X-Request-ID")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(apiResponse{Code: code, Message: message, Data: nil, RequestID: requestID})
}

func respondPaged[T any](w http.ResponseWriter, r *http.Request, items []T, pageKey, pageSizeKey string) {
	page := parsePositiveInt(r.URL.Query().Get(pageKey), 1)
	pageSize := parsePositiveInt(r.URL.Query().Get(pageSizeKey), 50)
	if pageSize > 200 {
		pageSize = 200
	}
	total := len(items)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	result := items[start:end]
	if result == nil {
		result = []T{}
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	w.Header().Set("X-Page", strconv.Itoa(page))
	w.Header().Set("X-Page-Size", strconv.Itoa(pageSize))
	pages := 0
	if total > 0 {
		pages = (total + pageSize - 1) / pageSize
	}
	// Keep data as an array for existing clients while also exposing metadata
	// in the envelope. New clients can use pagination without relying on CORS
	// readable headers.
	respondWithPagination(w, http.StatusOK, "success", result, r, &pagination{Page: page, PageSize: pageSize, Total: total, Pages: pages})
}

func parsePositiveInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return fallback
	}
	return parsed
}

func queryTime(r *http.Request, key string) (*time.Time, error) {
	value := strings.TrimSpace(r.URL.Query().Get(key))
	if value == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, errors.New(key + " 必须是 RFC3339 时间")
	}
	return &parsed, nil
}

// safeCSVCell prevents spreadsheet applications from interpreting exported
// identifiers and source labels as formulas when a file is opened directly.
func safeCSVCell(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@':
		return "'" + value
	default:
		return value
	}
}
