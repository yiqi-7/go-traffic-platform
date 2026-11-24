package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"traffic-platform/internal/model"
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

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	statePath := os.Getenv("STATE_PATH")
	if statePath == "" {
		statePath = filepath.Join("data", "state.db")
	}
	s, err := store.Open(statePath, os.Getenv("DATABASE_URL"))
	if err != nil {
		panic(err)
	}
	s.GenerateDemoEvents(time.Now().UTC())
	go scheduleAggregation(s)
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, http.StatusOK, "success", map[string]any{"status": "ok", "service": "traffic-platform-api", "time": time.Now().UTC(), "data": s.DataStatus()})
	})
	mux.HandleFunc("GET /api/admin/data-status", func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, http.StatusOK, "success", s.DataStatus())
	})
	mux.HandleFunc("GET /api/dashboard/overview", func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, http.StatusOK, "success", s.Overview())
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
		if intersectionID != "" && !s.HasIntersection(intersectionID) {
			respondError(w, r, http.StatusBadRequest, "UNKNOWN_INTERSECTION", "intersectionId 不存在于监测路口")
			return
		}
		respond(w, r, http.StatusOK, "success", s.TrendFiltered(model.TrendQuery{Range: r.URL.Query().Get("range"), Metric: r.URL.Query().Get("metric"), Interval: r.URL.Query().Get("interval"), IntersectionID: intersectionID, StartTime: start, EndTime: end}))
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
		respond(w, r, http.StatusOK, "success", s.TopIntersectionsFiltered(limit, start, end))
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
		items := s.ListAlertsFiltered(r.URL.Query().Get("level"), r.URL.Query().Get("status"), start, end)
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
			respondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "请求参数不完整或格式不正确")
			return
		}
		timestamp, err := time.Parse(time.RFC3339, request.Timestamp)
		if err != nil {
			respondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "timestamp 必须是 RFC3339 时间")
			return
		}
		if !s.HasIntersection(request.IntersectionID) {
			respondError(w, r, http.StatusBadRequest, "UNKNOWN_INTERSECTION", "intersectionId 不存在于监测路口")
			return
		}
		if timestamp.After(time.Now().UTC().Add(5 * time.Minute)) {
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

	listenAddr := os.Getenv("LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = ":" + port
	}
	server := &http.Server{Addr: listenAddr, Handler: withCORS(withRequestID(mux))}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		panic(err)
	}
}

func scheduleAggregation(s *store.Store) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		s.GenerateDemoEvents(time.Now().UTC())
		s.RunAggregation()
	}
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
