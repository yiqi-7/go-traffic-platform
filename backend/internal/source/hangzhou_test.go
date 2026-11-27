package source

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testWorkbook(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, err := writer.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(file, `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row><c t="inlineStr"><is><t>id</t></is></c><c t="inlineStr"><is><t>name</t></is></c><c t="inlineStr"><is><t>index</t></is></c><c t="inlineStr"><is><t>time</t></is></c></row><row><c t="inlineStr"><is><t>null</t></is></c><c t="inlineStr"><is><t>拥堵指数</t></is></c><c t="inlineStr"><is><t>0.56</t></is></c><c t="inlineStr"><is><t>2025-06-25 17:41:04.0</t></is></c></row></sheetData></worksheet>`)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestHangzhouCongestionClientParsesOfficialWorkbook(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		_, _ = w.Write(testWorkbook(t))
	}))
	defer server.Close()
	client := NewHangzhouCongestionClientForURL(server.URL)
	snapshot, err := client.Sync(context.Background())
	if err != nil || len(snapshot.Items) != 1 || snapshot.Items[0].Index != 0.56 {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
	if snapshot.ObservedAt == nil || snapshot.ObservedAt.Format(time.RFC3339) != "2025-06-25T09:41:04Z" {
		t.Fatalf("observedAt=%v", snapshot.ObservedAt)
	}
	status := client.Status()
	if !status.Healthy || status.Kind != "city-congestion-index" || status.RecordsObserved != 1 {
		t.Fatalf("status=%+v", status)
	}
}

func TestHangzhouCongestionClientRejectsInvalidWorkbook(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("not-xlsx")) }))
	defer server.Close()
	client := NewHangzhouCongestionClientForURL(server.URL)
	if _, err := client.Sync(context.Background()); err == nil {
		t.Fatal("invalid workbook accepted")
	}
}
