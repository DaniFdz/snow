package main

import (
	"testing"
	"time"
)

func TestResolveForecastWindowHorizon(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	_, _, includeDet, err := resolveForecastWindow("", "", 7, now)
	if err != nil || !includeDet {
		t.Fatalf("7-day forecast should include deterministic: det=%v err=%v", includeDet, err)
	}
	_, _, includeDet, err = resolveForecastWindow("2026-12-01", "2026-12-08", 7, now)
	if err != nil || includeDet {
		t.Fatalf("explicit 8-day window must suppress deterministic: det=%v err=%v", includeDet, err)
	}
	if _, _, _, err := resolveForecastWindow("2026-12-10", "2026-12-25", 7, now); err == nil {
		t.Fatalf("expected error when --to exceeds 16-day horizon")
	}
	if _, _, _, err := resolveForecastWindow("", "", 17, now); err == nil {
		t.Fatalf("expected error for --days 17 (>16 cap)")
	}
}
