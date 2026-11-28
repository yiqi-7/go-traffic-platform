package store

import (
	"testing"
	"time"

	"traffic-platform/internal/model"
)

func TestCongestionIndexDoesNotDependOnWindowVehicleCount(t *testing.T) {
	t.Setenv("TRAFFIC_FREE_FLOW_SPEED_KMH", "100")
	if got, want := congestionIndex(50), 50.0; got != want {
		t.Fatalf("congestionIndex(50) = %v, want %v", got, want)
	}
	// Vehicle count is intentionally not an input: a bucket with one vehicle
	// and a bucket with one hundred vehicles at the same speed are comparable.
	when := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	one := buildAggregates([]model.Event{{EventTime: when, VehicleCount: 1, AvgSpeed: 50}}, time.Minute)[""]
	hundred := buildAggregates([]model.Event{{EventTime: when, VehicleCount: 100, AvgSpeed: 50}}, time.Minute)[""]
	if one[0].CongestionIndex != hundred[0].CongestionIndex {
		t.Fatalf("vehicle count changed congestion score: one=%v hundred=%v", one[0].CongestionIndex, hundred[0].CongestionIndex)
	}
}

func TestCongestionIndexUsesConfiguredFreeFlowSpeedAndBounds(t *testing.T) {
	t.Setenv("TRAFFIC_FREE_FLOW_SPEED_KMH", "80")
	if got, want := congestionIndex(60), 25.0; got != want {
		t.Fatalf("congestionIndex(60) = %v, want %v", got, want)
	}
	if got := congestionIndex(100); got != 0 {
		t.Fatalf("free-flow speed should not be congested: %v", got)
	}
	if got := congestionIndex(0); got != 0 {
		t.Fatalf("missing speed should have no score: %v", got)
	}
	when := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	stopped := buildAggregates([]model.Event{{EventTime: when, VehicleCount: 10, AvgSpeed: 0}}, time.Minute)[""]
	if got, want := stopped[0].CongestionIndex, 100.0; got != want {
		t.Fatalf("an observed stopped bucket should be fully congested: got %v want %v", got, want)
	}
}
