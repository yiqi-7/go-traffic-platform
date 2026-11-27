package store

import (
	"sort"
	"strings"
	"time"
	"traffic-platform/internal/model"
)

// metricEventsLocked keeps saved imports and demo history out of the active city.
func (s *Store) metricEventsLocked() []model.Event {
	if s.activeMetricSource == "" {
		return s.events
	}
	result := make([]model.Event, 0)
	for _, e := range s.events {
		if e.Source == s.activeMetricSource {
			result = append(result, e)
		}
	}
	return result
}

func (s *Store) metricIntersectionLocked(id string) bool {
	if s.activeMetricSource == "" {
		return true
	}
	for _, item := range s.intersections {
		if item.ID == id {
			return item.Source == s.activeMetricSource
		}
	}
	return false
}

// RegisterIntersections retains upstream identity, coordinates and direction across restarts.
func (s *Store) RegisterIntersections(items []model.Intersection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, item := range items {
		if strings.TrimSpace(item.ID) == "" {
			continue
		}
		found := false
		for i := range s.intersections {
			if s.intersections[i].ID == item.ID {
				found = true
				if s.intersections[i] != item {
					s.intersections[i] = item
					changed = true
				}
				break
			}
		}
		if !found {
			s.intersections = append(s.intersections, item)
			changed = true
		}
	}
	if changed {
		s.persistLocked()
	}
}

// AddEvents persists a batch atomically; deterministic source/window IDs make
// repeated polling, restarts and daily history backfill idempotent.
func (s *Store) AddEvents(events []model.Event) (inserted, duplicate, rejected int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := make(map[string]bool, len(s.events))
	for _, e := range s.events {
		known[e.Source+"\x00"+e.ID] = true
	}
	locations := make(map[string]bool, len(s.intersections))
	for _, v := range s.intersections {
		locations[v.ID] = true
	}
	for _, e := range events {
		if e.ID == "" || !locations[e.IntersectionID] || e.VehicleCount < 0 || e.AvgSpeed < 0 {
			rejected++
			continue
		}
		key := e.Source + "\x00" + e.ID
		if known[key] {
			duplicate++
			continue
		}
		s.events = append(s.events, e)
		known[key] = true
		inserted++
	}
	s.eventRejected += int64(rejected)
	if inserted > 0 {
		s.refreshAggregatesLocked()
		s.persistLocked()
	}
	return
}

// ExportEvents returns the currently active metric events, optionally narrowed
// by source and an inclusive event-time range. The returned slice is sorted so
// CSV exports remain deterministic across storage backends and restarts.
func (s *Store) ExportEvents(source string, startTime, endTime *time.Time) []model.Event {
	s.mu.RLock()
	defer s.mu.RUnlock()

	source = strings.TrimSpace(source)
	items := make([]model.Event, 0)
	for _, event := range s.metricEventsLocked() {
		if source != "" && event.Source != source {
			continue
		}
		if startTime != nil && event.EventTime.Before(*startTime) {
			continue
		}
		if endTime != nil && event.EventTime.After(*endTime) {
			continue
		}
		items = append(items, event)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].EventTime.Equal(items[j].EventTime) {
			return items[i].ID < items[j].ID
		}
		return items[i].EventTime.Before(items[j].EventTime)
	})
	return items
}

func (s *Store) UpsertExternalSource(value model.ExternalSourceStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.externalSources {
		if s.externalSources[i].Name == value.Name && s.externalSources[i].Kind == value.Kind {
			s.externalSources[i] = value
			return
		}
	}
	s.externalSources = append(s.externalSources, value)
}
