package main

import (
	"context"
	"math"
	"testing"
	"time"
)

func TestEnsembleStatsAndAgreement(t *testing.T) {
	body := []byte(`{
		"latitude": 42.75,
		"longitude": -0.25,
		"hourly": {
			"time": ["2026-12-05T00:00", "2026-12-05T01:00", "2026-12-06T00:00"],
			"snowfall": [1.0, 1.0, 0.0],
			"snowfall_member01": [5.0, 6.0, 0.0],
			"snowfall_member02": [10.0, 12.0, 0.0],
			"snowfall_member03": [0.0, 0.0, 0.0],
			"snow_depth": [0.10, 0.15, 0.12],
			"snow_depth_member01": [0.20, 0.30, 0.25],
			"snow_depth_member02": [0.40, 0.50, 0.45],
			"snow_depth_member03": [0.05, 0.05, 0.05]
		}
	}`)
	dist, oorReason, err := parseEnsembleResponse(body, "ecmwf_ifs025", "2026-12-05", "2026-12-06")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if oorReason != "" {
		t.Fatalf("expected in-range window, got %q", oorReason)
	}
	if dist.Members != 4 {
		t.Fatalf("members = %d, want 4", dist.Members)
	}
	if dist.MedianCM != 6.5 || dist.P10 != 0.5 || dist.P20 != 0.25 || dist.MaxCM != 22 {
		t.Fatalf("got %+v", dist)
	}
	if dist.CellDepthMedianCM == nil || *dist.CellDepthMedianCM != 22.5 {
		t.Fatalf("cell depth median = %v, want 22.5", dist.CellDepthMedianCM)
	}
}

func TestEnsembleAllNullAndPartialWindowRejected(t *testing.T) {
	allNull := []byte(`{
		"latitude": 42.75,
		"longitude": -0.25,
		"hourly": {
			"time": ["2026-12-12T00:00", "2026-12-13T00:00"],
			"snowfall": [null, null],
			"snowfall_member01": [null, null]
		}
	}`)
	dist, oor, err := parseEnsembleResponse(allNull, "gfs025", "2026-12-12", "2026-12-13")
	if err != nil || oor == "" || dist != nil {
		t.Fatalf("all-null ensemble window must be treated as unavailable, got dist=%+v oor=%q err=%v", dist, oor, err)
	}

	partial := []byte(`{
		"latitude": 42.75,
		"longitude": -0.25,
		"hourly": {
			"time": ["2026-12-14T00:00", "2026-12-15T00:00", "2026-12-16T00:00"],
			"snowfall": [1.0, 2.0, 3.0]
		}
	}`)
	dist, oor, err = parseEnsembleResponse(partial, "ecmwf_ifs025", "2026-12-14", "2026-12-20")
	if err != nil || oor == "" || dist != nil {
		t.Fatalf("partially overlapping window must return outOfRange, got dist=%+v oor=%q err=%v", dist, oor, err)
	}
}

func TestModelDisagreement(t *testing.T) {
	ec := &ModelDistribution{Model: "ecmwf_ifs025", MedianCM: 2.4, P10: 0.20, P20: 0.05}
	gfsZero := &ModelDistribution{Model: "gfs025", MedianCM: 0.0, P10: 0.0, P20: 0.0}
	if ok, note := CheckModelAgreement(ec, gfsZero); ok || note == "" {
		t.Fatalf("expected unreliable when ECMWF predicts 2.4cm/20%% and GFS is dry, got ok=%v note=%q", ok, note)
	}

	ecTail := &ModelDistribution{Model: "ecmwf_ifs025", MedianCM: 3.5, P10: 0.29, P20: 0.16}
	gfsTrace := &ModelDistribution{Model: "gfs025", MedianCM: 0.0, P10: 0.06, P20: 0.0}
	if ok, _ := CheckModelAgreement(ecTail, gfsTrace); ok {
		t.Fatalf("expected unreliable when ECMWF has 16%% P20 and GFS has 0%% P20 / 0 median")
	}

	gfsAgree := &ModelDistribution{Model: "gfs025", MedianCM: 3.0, P10: 0.25, P20: 0.05}
	if ok, note := CheckModelAgreement(ec, gfsAgree); !ok {
		t.Fatalf("expected reliable when models agree, got note=%q", note)
	}

	ecBig := &ModelDistribution{Model: "ecmwf_ifs025", MedianCM: 40.0, P10: 0.90}
	gfsSmall := &ModelDistribution{Model: "gfs025", MedianCM: 4.0, P10: 0.20}
	if ok, _ := CheckModelAgreement(ecBig, gfsSmall); ok {
		t.Fatalf("expected unreliable when models diverge by >3x and >=15 cm")
	}
}

func TestElevationRequired(t *testing.T) {
	client := NewHTTPClient(true)
	r := Resort{ID: "test", Lat: 42.77, Lon: -0.37}
	if _, _, err := FetchEnsembleModel(context.Background(), client, r, 0, "ecmwf_ifs025", "2026-12-05", "2026-12-08"); err == nil {
		t.Fatalf("expected error when elevation is 0")
	}
}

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

func TestClimatologyGlacierAndWrapSeason(t *testing.T) {
	glacier := []byte(`{
		"daily": {
			"time": ["2023-12-01", "2023-12-02", "2024-12-01", "2024-12-02"],
			"snow_depth_mean": [5.0, 5.5, 5.2, 5.4]
		}
	}`)
	res, err := parseClimatologyResponse(glacier, "12-01", "12-02", 2023, 2024)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !res.Suspect || math.Abs(res.MeanCM-527.5) > 0.1 {
		t.Fatalf("unexpected glacier result: %+v", res)
	}

	// Wrap-around window 12-31..01-01:
	// Partial 2023-01-01 (only 1 day) must be skipped.
	// Winter 23/24: 2023-12-31 (10cm) + 2024-01-01 (10cm) -> mean 10cm.
	// Winter 24/25: 2024-12-31 (50cm) + 2025-01-01 (50cm) -> mean 50cm.
	wrap := []byte(`{
		"daily": {
			"time": ["2023-01-01", "2023-12-31", "2024-01-01", "2024-12-31", "2025-01-01"],
			"snow_depth_mean": [0.90, 0.10, 0.10, 0.50, 0.50]
		}
	}`)
	res, err = parseClimatologyResponse(wrap, "12-31", "01-01", 2023, 2024)
	if err != nil {
		t.Fatalf("unexpected wrap err: %v", err)
	}
	if res.Years != 2 || res.MinYearCM != 10 || res.MaxYearCM != 50 || res.MeanCM != 30 {
		t.Fatalf("wrap season grouping wrong: %+v", res)
	}
}
