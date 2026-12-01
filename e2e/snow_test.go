package e2e

import (
	"os"
	"testing"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
	"github.com/DaniFdz/snow-cli/internal/openmeteo"
	"github.com/DaniFdz/snow-cli/internal/reports"
	"github.com/DaniFdz/snow-cli/internal/resorts"
)

func TestLiveUpstreams(t *testing.T) {
	if os.Getenv("SNOW_E2E") != "1" {
		t.Skip("live upstream smoke test: set SNOW_E2E=1 to run")
	}

	catalog, err := resorts.Load("")
	if err != nil {
		t.Fatalf("load embedded resort catalog: %v", err)
	}
	site := lookupResort(t, catalog, "boi-taull")
	loc, err := time.LoadLocation(site.Timezone)
	if err != nil {
		t.Fatalf("load timezone %q: %v", site.Timezone, err)
	}
	day := time.Now().In(loc).AddDate(0, 0, 1).Format("2006-01-02")
	client := httpcache.New(true)

	for _, family := range []string{"ecmwf_ifs025", "gfs025"} {
		t.Run("ensemble/"+family, func(t *testing.T) {
			dist, outOfRange, err := openmeteo.FetchEnsembleModel(t.Context(), client, site, site.AltMid, family, day, day)
			if err != nil {
				t.Fatalf("%s ensemble %s: %v", family, day, err)
			}
			if outOfRange != "" {
				t.Fatalf("%s ensemble window %s unusable: %s", family, day, outOfRange)
			}
			if dist == nil {
				t.Fatalf("%s ensemble returned no distribution for %s", family, day)
			}
			if dist.Members < 2 {
				t.Fatalf("%s has %d complete snowfall members for %s, want at least 2", family, dist.Members, day)
			}
			t.Logf("%s: %d complete snowfall members on %s at %dm", family, dist.Members, day, site.AltMid)
		})
	}

	t.Run("era5-climatology", func(t *testing.T) {
		const startYear, endYear = 2010, 2012
		clim, err := openmeteo.FetchClimatology(t.Context(), client, site, site.AltMid, "12-28", "01-03", startYear, endYear)
		if err != nil {
			t.Fatalf("ERA5 climatology: %v", err)
		}
		if want := endYear - startYear + 1; clim.Years != want {
			t.Fatalf("complete seasons = %d, want %d", clim.Years, want)
		}
		t.Logf("ERA5: %d complete December–January seasons", clim.Years)
	})

	t.Run("temperature/base-vs-top", func(t *testing.T) {
		if site.AltBase <= 0 || site.AltTop-site.AltBase < 500 {
			t.Fatalf("%s base/top %dm/%dm: want positive elevations at least 500m apart", site.ID, site.AltBase, site.AltTop)
		}
		base, err := openmeteo.FetchDeterministicWindow(t.Context(), client, site, site.AltBase, day, day)
		if err != nil {
			t.Fatalf("deterministic window %s at %dm: %v", day, site.AltBase, err)
		}
		top, err := openmeteo.FetchDeterministicWindow(t.Context(), client, site, site.AltTop, day, day)
		if err != nil {
			t.Fatalf("deterministic window %s at %dm: %v", day, site.AltTop, err)
		}
		if base.TempMinC == nil || base.TempMaxC == nil || top.TempMinC == nil || top.TempMaxC == nil {
			t.Fatalf("%s %s returned nil daily temperatures: base=%+v top=%+v", site.ID, day, base, top)
		}
		t.Logf("%s on %s: min/max %.1f/%.1f C at %dm, %.1f/%.1f C at %dm",
			site.ID, day, *base.TempMinC, *base.TempMaxC, site.AltBase, *top.TempMinC, *top.TempMaxC, site.AltTop)
		if *top.TempMinC >= *base.TempMinC || *top.TempMaxC >= *base.TempMaxC {
			t.Fatal("expected lower modeled minimum and maximum temperatures at the higher elevation")
		}
	})

	for _, feed := range []struct{ adapter, resortID string }{
		{"npy", "luz-ardiden"},
		{"pirineu365", site.ID},
	} {
		t.Run("report/"+feed.adapter, func(t *testing.T) {
			r := lookupResort(t, catalog, feed.resortID)
			if r.Report.Adapter != feed.adapter {
				t.Fatalf("catalog adapter for %s = %q, want %q", r.ID, r.Report.Adapter, feed.adapter)
			}
			rep := reports.Fetch(t.Context(), client, r)
			offSeason := feed.adapter == "pirineu365" && rep.State == reports.StateNoReport && rep.Note == "off-season (is_winter=false)"
			if rep.State != reports.StateOpen && rep.State != reports.StateClosed && !offSeason {
				t.Fatalf("%s %s: state=%s note=%q", r.ID, feed.adapter, rep.State, rep.Note)
			}
			t.Logf("%s %s: state=%s updated=%q note=%q", r.ID, feed.adapter, rep.State, rep.UpdatedAt, rep.Note)
		})
	}
}

func lookupResort(t *testing.T, catalog []resorts.Resort, id string) resorts.Resort {
	t.Helper()
	for _, r := range catalog {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("resort %q missing from embedded catalog", id)
	return resorts.Resort{}
}
