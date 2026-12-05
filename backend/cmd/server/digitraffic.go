package main

import (
	"context"
	"fmt"
	"time"
	"traffic-platform/internal/model"
	"traffic-platform/internal/source"
	"traffic-platform/internal/store"
)

func registerDigitrafficStations(s *store.Store, stations []source.DigitrafficStation, sourceName string) {
	locations := make([]model.Intersection, 0, len(stations)*2)
	for _, station := range stations {
		for i, direction := range []string{station.Direction1, station.Direction2} {
			id := station.Intersection1
			if i == 1 {
				id = station.Intersection2
			}
			locations = append(locations, model.Intersection{ID: id, Name: fmt.Sprintf("%s · %s方向", station.Name, direction), Zone: station.Municipality, Direction: direction, Latitude: station.Latitude, Longitude: station.Longitude, ExternalID: station.ExternalID, Source: sourceName})
		}
	}
	s.RegisterIntersections(locations)
}

func syncDigitraffic(ctx context.Context, s *store.Store, client *source.DigitrafficClient) {
	pollCtx, cancel := context.WithTimeout(ctx, time.Duration(2*len(client.Config().StationIDs))*client.Config().Timeout+time.Second)
	defer cancel()
	snapshot, err := client.Sync(pollCtx)
	if err == nil {
		registerDigitrafficStations(s, snapshot.Stations, client.Config().SourceName)
		events := make([]model.Event, 0, len(snapshot.Events))
		for _, item := range snapshot.Events {
			events = append(events, item.Event)
		}
		inserted, duplicate, rejected := s.AddEvents(events)
		client.RecordSyncResult(inserted, duplicate, rejected)
	}
	s.UpsertExternalSource(externalSourceStatus(client.Status()))
}
