package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DaniFdz/snow-cli/internal/reports"
)

func TestVersionFlag(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"--version"}, &out, &out); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.HasPrefix(out.String(), "snow ") {
		t.Fatalf("unexpected version output: %q", out.String())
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

func TestMeasuredLabel(t *testing.T) {
	depth := 40
	cases := []struct {
		name string
		rep  reports.Report
		want string
	}{
		{"opening report", reports.Report{State: reports.StateOpen}, "yes"},
		{"closed report", reports.Report{State: reports.StateClosed, DepthBaseCM: &depth}, "yes"},
		{"depth only", reports.Report{State: reports.StateNoReport, DepthBaseCM: &depth}, "partial"},
		{"nothing measured", reports.Report{State: reports.StateNoReport}, "no"},
	}
	for _, tc := range cases {
		if got := measuredLabel(tc.rep); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
