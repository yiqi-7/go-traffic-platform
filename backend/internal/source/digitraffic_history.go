package source

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"traffic-platform/internal/model"
)

const DefaultDigitrafficHistoryURL = "https://tie.digitraffic.fi/api/tms/v1/history/raw"

type DigitrafficHistoryConfig struct {
	BaseURL    string
	SourceName string
	Timeout    time.Duration
	UserAgent  string
	Location   *time.Location
}

type DigitrafficHistoryClient struct {
	cfg        DigitrafficHistoryConfig
	httpClient *http.Client
}

type DigitrafficHistoryResult struct {
	StationID    int
	TMSNumber    int
	Day          time.Time
	Events       []DigitrafficEvent
	RowsRead     int
	RowsAccepted int
	RowsRejected int
}

func DigitrafficHistoryConfigFromEnv() DigitrafficHistoryConfig {
	return DigitrafficHistoryConfig{BaseURL: valueOr(os.Getenv("DIGITRAFFIC_HISTORY_URL"), DefaultDigitrafficHistoryURL), SourceName: valueOr(os.Getenv("DIGITRAFFIC_SOURCE_NAME"), DigitrafficSourceName), Timeout: parseDurationEnv("DIGITRAFFIC_HISTORY_TIMEOUT", 30*time.Second), UserAgent: valueOr(os.Getenv("DIGITRAFFIC_USER_AGENT"), "GoTrafficPlatform/1.0")}
}

func NewDigitrafficHistoryClient(cfg DigitrafficHistoryConfig) (*DigitrafficHistoryClient, error) {
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultDigitrafficHistoryURL
	}
	if err := validateDigitrafficURL(cfg.BaseURL); err != nil {
		return nil, err
	}
	if cfg.SourceName == "" {
		cfg.SourceName = DigitrafficSourceName
	}
	if strings.EqualFold(cfg.SourceName, "simulator") {
		return nil, fmt.Errorf("history source cannot be simulator")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "GoTrafficPlatform/1.0"
	}
	if cfg.Location == nil {
		var err error
		cfg.Location, err = time.LoadLocation("Europe/Helsinki")
		if err != nil {
			return nil, fmt.Errorf("load Helsinki timezone: %w", err)
		}
	}
	return &DigitrafficHistoryClient{cfg: cfg, httpClient: &http.Client{Timeout: cfg.Timeout}}, nil
}

// FetchDay groups valid individual vehicle records into occupied five-minute
// direction windows. IDs match the live adapter so overlaps are idempotent.
// The file's date and time are local Finnish time, not UTC.
func (c *DigitrafficHistoryClient) FetchDay(ctx context.Context, station DigitrafficStation, tmsNumber int, day time.Time) (DigitrafficHistoryResult, error) {
	if c == nil || station.ID <= 0 || tmsNumber <= 0 {
		return DigitrafficHistoryResult{}, fmt.Errorf("valid client, station and TMS number required")
	}
	local := day.In(c.cfg.Location)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, c.cfg.Location)
	// The CSV carries no UTC offset: the repeated clock hour on the autumn change
	// cannot be disambiguated. The spring transition has no repeated hour.
	if dayStart.AddDate(0, 0, 1).Sub(dayStart) == 25*time.Hour {
		return DigitrafficHistoryResult{}, fmt.Errorf("raw history on a daylight-saving transition day is ambiguous")
	}
	endpoint := fmt.Sprintf("%s/lamraw_%d_%d_%d.csv", strings.TrimRight(c.cfg.BaseURL, "/"), tmsNumber, local.Year()%100, local.YearDay())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return DigitrafficHistoryResult{}, err
	}
	req.Header.Set("Accept", "text/csv")
	req.Header.Set("Digitraffic-User", c.cfg.UserAgent)
	// Default HTTP transport negotiates gzip and decodes it transparently.
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return DigitrafficHistoryResult{}, fmt.Errorf("request Digitraffic history: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DigitrafficHistoryResult{}, fmt.Errorf("Digitraffic history returned HTTP %d", resp.StatusCode)
	}
	limited := &io.LimitedReader{R: resp.Body, N: 64<<20 + 1}
	result := DigitrafficHistoryResult{StationID: station.ID, TMSNumber: tmsNumber, Day: dayStart, Events: []DigitrafficEvent{}}
	type bucket struct {
		count    int
		speedSum float64
	}
	type key struct {
		start     time.Time
		direction int
	}
	buckets := map[key]bucket{}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		if line == "" {
			continue
		}
		result.RowsRead++
		row, ok := parseDigitrafficRawHistory(line)
		if !ok || row.tms != tmsNumber || row.year != local.Year()%100 || row.day != local.YearDay() {
			result.RowsRejected++
			continue
		}
		window := time.Date(local.Year(), local.Month(), local.Day(), row.hour, row.minute/5*5, 0, 0, c.cfg.Location).UTC()
		k := key{start: window, direction: row.direction}
		b := buckets[k]
		b.count++
		b.speedSum += row.speed
		buckets[k] = b
		result.RowsAccepted++
	}
	if err := scanner.Err(); err != nil {
		return DigitrafficHistoryResult{}, fmt.Errorf("read history CSV: %w", err)
	}
	if limited.N == 0 {
		return DigitrafficHistoryResult{}, fmt.Errorf("history CSV exceeds 64 MB")
	}
	if result.RowsRead > 0 && result.RowsAccepted == 0 {
		return result, fmt.Errorf("history CSV contains no valid observations")
	}
	for k, b := range buckets {
		intersection := station.Intersection1
		if k.direction == 2 {
			intersection = station.Intersection2
		}
		if intersection == "" {
			intersection = digitrafficIntersectionID(c.cfg.SourceName, station.ID, k.direction)
		}
		event := model.Event{ID: digitrafficEventID(c.cfg.SourceName, station.ID, k.direction, k.start, 5*time.Minute), IntersectionID: intersection, EventTime: k.start, VehicleCount: b.count, AvgSpeed: b.speedSum / float64(b.count), Source: c.cfg.SourceName, WindowSeconds: 300, MeasurementKind: "raw"}
		result.Events = append(result.Events, DigitrafficEvent{Event: event, StationID: station.ID, Direction: k.direction, FlowRateKplH: float64(b.count * 12), CountEstimated: false, WindowStart: k.start, WindowEnd: k.start.Add(5 * time.Minute)})
	}
	sort.Slice(result.Events, func(i, j int) bool {
		a, b := result.Events[i], result.Events[j]
		if a.WindowStart.Equal(b.WindowStart) {
			return a.Direction < b.Direction
		}
		return a.WindowStart.Before(b.WindowStart)
	})
	return result, nil
}

type digitrafficRawHistoryRow struct {
	tms, year, day, hour, minute, direction int
	speed                                   float64
}

func parseDigitrafficRawHistory(line string) (digitrafficRawHistoryRow, bool) {
	fields := strings.Split(line, ";")
	if len(fields) != 16 {
		return digitrafficRawHistoryRow{}, false
	}
	ints := map[int]int{}
	for _, index := range []int{0, 1, 2, 3, 4, 5, 6, 8, 9, 10, 12} {
		value, err := strconv.Atoi(strings.TrimSpace(fields[index]))
		if err != nil {
			return digitrafficRawHistoryRow{}, false
		}
		ints[index] = value
	}
	length, errLength := strconv.ParseFloat(strings.TrimSpace(fields[7]), 64)
	speed, errSpeed := strconv.ParseFloat(strings.TrimSpace(fields[11]), 64)
	if errLength != nil || errSpeed != nil || math.IsNaN(length) || math.IsInf(length, 0) || math.IsNaN(speed) || math.IsInf(speed, 0) {
		return digitrafficRawHistoryRow{}, false
	}
	if ints[0] <= 0 || ints[1] < 0 || ints[1] > 99 || ints[2] < 1 || ints[2] > 366 || ints[3] < 0 || ints[3] > 23 || ints[4] < 0 || ints[4] > 59 || ints[5] < 0 || ints[5] > 59 || ints[6] < 0 || ints[6] > 999 || ints[8] < 1 || ints[9] < 1 || ints[9] > 2 || ints[10] < 1 || ints[10] > 9 || ints[12] != 0 || length <= 1 || length > 39.8 || speed < 2 || speed >= 199 {
		return digitrafficRawHistoryRow{}, false
	}
	return digitrafficRawHistoryRow{tms: ints[0], year: ints[1], day: ints[2], hour: ints[3], minute: ints[4], direction: ints[9], speed: speed}, true
}
