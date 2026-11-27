package main

import (
	"context"
	"fmt"
	"strings"
	"time"
	"traffic-platform/internal/model"
	"traffic-platform/internal/source"
	"traffic-platform/internal/store"
)

func runDigitrafficHistory(ctx context.Context, s *store.Store, live *source.DigitrafficClient) {
	client, err := source.NewDigitrafficHistoryClient(source.DigitrafficHistoryConfigFromEnv())
	status := model.ExternalSourceStatus{Name: live.Config().SourceName + "-history", Kind: "digitraffic-history", Enabled: true, Configured: err == nil}
	if err != nil {
		status.LastError = err.Error()
		s.UpsertExternalSource(status)
		return
	}
	location, _ := time.LoadLocation("Europe/Helsinki")
	completed := map[string]bool{}
	pollSourceAtInterval(ctx, 6*time.Hour, func() {
		attempted := time.Now().UTC()
		status.LastAttemptAt = &attempted
		status.LastError = ""
		status.Healthy = false
		status.RecordsObserved = 0
		s.UpsertExternalSource(status)
		stations, fetchErr := live.FetchStations(ctx)
		if fetchErr != nil {
			status.LastError = fetchErr.Error()
			s.UpsertExternalSource(status)
			return
		}
		registerDigitrafficStations(s, stations, live.Config().SourceName)
		now := time.Now().In(location)
		errors := []string{}
		for days := 1; days <= 7; days++ {
			day := now.AddDate(0, 0, -days)
			for _, station := range stations {
				key := fmt.Sprintf("%d:%s", station.ID, day.Format("2006-01-02"))
				if completed[key] {
					continue
				}
				if ctx.Err() != nil {
					return
				}
				result, dayErr := client.FetchDay(ctx, station, station.TMSNumber, day)
				if dayErr != nil {
					errors = append(errors, key+": "+dayErr.Error())
					continue
				}
				events := make([]model.Event, 0, len(result.Events))
				for _, item := range result.Events {
					events = append(events, item.Event)
				}
				inserted, duplicate, rejected := s.AddEvents(events)
				status.RecordsInserted += inserted
				status.RecordsDuplicate += duplicate
				status.RecordsRejected += rejected
				status.RecordsObserved += result.RowsAccepted
				if rejected == 0 {
					completed[key] = true
				} else {
					errors = append(errors, key+": station mapping failed")
				}
				succeeded := time.Now().UTC()
				status.LastSuccessAt = &succeeded
				s.UpsertExternalSource(status)
			}
		}
		status.Healthy = len(errors) == 0
		status.LastError = strings.Join(errors, "; ")
		s.UpsertExternalSource(status)
	})
}
