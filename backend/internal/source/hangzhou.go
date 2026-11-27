package source

// HangzhouCongestionClient reads the public sample workbook published by the
// Hangzhou Open Data Platform. The workbook contains a city congestion index
// and timestamp, but no vehicle count, speed, or intersection identifier;
// observations therefore stay separate from model.Event.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultHangzhouCongestionURL = "https://data.hangzhou.gov.cn/dop/dataOpen/downDataSample.action?source_id=84908"

type CongestionObservation struct {
	Index      float64   `json:"index"`
	ObservedAt time.Time `json:"observedAt"`
}

type HangzhouCongestionSnapshot struct {
	SourceName string                  `json:"sourceName"`
	DatasetID  string                  `json:"datasetId"`
	ObservedAt *time.Time              `json:"observedAt,omitempty"`
	Items      []CongestionObservation `json:"items"`
}

type HangzhouCongestionClient struct {
	URL        string
	SourceName string
	DatasetID  string
	HTTPClient *http.Client
	mu         sync.RWMutex
	status     Status
	snapshot   HangzhouCongestionSnapshot
}

// NewHangzhouCongestionClientForURL is kept small and explicit for tests and
// local mirrors; production uses NewHangzhouCongestionClient and its env vars.
func NewHangzhouCongestionClientForURL(endpoint string) *HangzhouCongestionClient {
	client := NewHangzhouCongestionClient()
	client.URL = strings.TrimSpace(endpoint)
	return client
}

func NewHangzhouCongestionClient() *HangzhouCongestionClient {
	url := strings.TrimSpace(os.Getenv("HANGZHOU_CONGESTION_SOURCE_URL"))
	if url == "" {
		url = DefaultHangzhouCongestionURL
	}
	name := strings.TrimSpace(os.Getenv("HANGZHOU_CONGESTION_SOURCE_NAME"))
	if name == "" {
		name = "hangzhou-city-congestion-index"
	}
	datasetID := strings.TrimSpace(os.Getenv("HANGZHOU_CONGESTION_DATASET_ID"))
	if datasetID == "" {
		datasetID = "84908"
	}
	return &HangzhouCongestionClient{URL: url, SourceName: name, DatasetID: datasetID, HTTPClient: &http.Client{Timeout: parseDurationEnv("HANGZHOU_CONGESTION_SOURCE_TIMEOUT", 15*time.Second)}}
}

func (c *HangzhouCongestionClient) Status() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	status := c.status
	status.Name = c.SourceName
	status.Kind = "city-congestion-index"
	status.Configured = strings.TrimSpace(c.URL) != ""
	status.Enabled = true
	return status
}

func (c *HangzhouCongestionClient) Snapshot() HangzhouCongestionSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	copy := c.snapshot
	copy.Items = append([]CongestionObservation(nil), c.snapshot.Items...)
	if copy.Items == nil {
		copy.Items = []CongestionObservation{}
	}
	if copy.ObservedAt != nil {
		value := *copy.ObservedAt
		copy.ObservedAt = &value
	}
	return copy
}

func (c *HangzhouCongestionClient) Sync(ctx context.Context) (HangzhouCongestionSnapshot, error) {
	if c == nil {
		return HangzhouCongestionSnapshot{}, errors.New("Hangzhou congestion source is nil")
	}
	attempted := time.Now().UTC()
	c.mu.Lock()
	c.status = Status{Name: c.SourceName, Kind: "city-congestion-index", Configured: strings.TrimSpace(c.URL) != "", Enabled: true, LastAttemptAt: &attempted}
	c.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return c.fail(errors.New("Hangzhou congestion request could not be created"))
	}
	req.Header.Set("Accept", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet, application/octet-stream")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return c.fail(errors.New("Hangzhou congestion request failed"))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return c.fail(fmt.Errorf("Hangzhou congestion source returned HTTP %d", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return c.fail(errors.New("Hangzhou congestion response could not be read"))
	}
	items, err := parseXLSXCongestion(body)
	if err != nil {
		return c.fail(err)
	}
	snapshot := HangzhouCongestionSnapshot{SourceName: c.SourceName, DatasetID: c.DatasetID, Items: items}
	if len(items) > 0 {
		latest := items[len(items)-1].ObservedAt
		snapshot.ObservedAt = &latest
	}
	succeeded := time.Now().UTC()
	c.mu.Lock()
	c.status.Healthy = true
	c.status.LastError = ""
	c.status.LastSuccessAt = &succeeded
	c.status.RecordsObserved = len(items)
	c.snapshot = snapshot
	c.mu.Unlock()
	return snapshot, nil
}

func (c *HangzhouCongestionClient) fail(err error) (HangzhouCongestionSnapshot, error) {
	c.mu.Lock()
	c.status.Healthy = false
	c.status.LastError = err.Error()
	c.mu.Unlock()
	return HangzhouCongestionSnapshot{}, err
}

type xlsxWorksheet struct {
	Rows []xlsxRow `xml:"sheetData>row"`
}
type xlsxRow struct {
	Cells []xlsxCell `xml:"c"`
}
type xlsxCell struct {
	Ref    string `xml:"r,attr"`
	Type   string `xml:"t,attr"`
	Value  string `xml:"v"`
	Inline struct {
		Text string `xml:"t"`
	} `xml:"is"`
}

func parseXLSXCongestion(data []byte) ([]CongestionObservation, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("Hangzhou congestion source is not a valid XLSX workbook")
	}
	var sheet io.ReadCloser
	for _, file := range reader.File {
		if file.Name == "xl/worksheets/sheet1.xml" {
			sheet, err = file.Open()
			break
		}
	}
	if sheet == nil {
		return nil, errors.New("Hangzhou congestion workbook has no first sheet")
	}
	defer sheet.Close()
	var worksheet xlsxWorksheet
	if err := xml.NewDecoder(sheet).Decode(&worksheet); err != nil {
		return nil, fmt.Errorf("decode Hangzhou congestion workbook: %w", err)
	}
	items := make([]CongestionObservation, 0, len(worksheet.Rows))
	for rowIndex, row := range worksheet.Rows {
		if rowIndex == 0 || len(row.Cells) < 4 {
			continue
		}
		indexText := cellText(row.Cells[2])
		timeText := cellText(row.Cells[3])
		value, err := strconv.ParseFloat(strings.TrimSpace(indexText), 64)
		if err != nil || value < 0 {
			return nil, fmt.Errorf("Hangzhou congestion row %d has invalid index", rowIndex+1)
		}
		observed, err := time.ParseInLocation("2006-01-02 15:04:05.0", strings.TrimSpace(timeText), time.FixedZone("Asia/Shanghai", 8*60*60))
		if err != nil {
			return nil, fmt.Errorf("Hangzhou congestion row %d has invalid timestamp", rowIndex+1)
		}
		items = append(items, CongestionObservation{Index: value, ObservedAt: observed.UTC()})
	}
	return items, nil
}

func cellText(cell xlsxCell) string {
	if cell.Type == "inlineStr" {
		return cell.Inline.Text
	}
	return cell.Value
}
