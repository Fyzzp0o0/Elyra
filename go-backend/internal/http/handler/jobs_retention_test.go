package handler

import (
	"testing"
	"time"
)

func TestDurationUntilNextSubscriptionTrafficRetention(t *testing.T) {
	loc := time.FixedZone("test", 8*3600)

	before := time.Date(2026, 12, 7, 3, 0, 0, 0, loc)
	if got, want := durationUntilNextSubscriptionTrafficRetention(before), 21*time.Hour+5*time.Minute; got != want {
		t.Fatalf("before retention time: got %v, want %v", got, want)
	}

	after := time.Date(2026, 12, 7, 0, 6, 0, 0, loc)
	if got, want := durationUntilNextSubscriptionTrafficRetention(after), 23*time.Hour+59*time.Minute; got != want {
		t.Fatalf("after retention time: got %v, want %v", got, want)
	}

	exact := time.Date(2026, 12, 7, 0, 5, 0, 0, loc)
	if got, want := durationUntilNextSubscriptionTrafficRetention(exact), 24*time.Hour; got != want {
		t.Fatalf("exact retention time: got %v, want %v", got, want)
	}
}
