package reports

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
	"github.com/DaniFdz/snow-cli/internal/resorts"
)

type State string

const (
	StateNoReport State = "no_report"
	StateClosed   State = "closed"
	StateOpen     State = "open"
	StateError    State = "error"

	reportTTL = 30 * time.Minute
)

type Report struct {
	Adapter      string   `json:"adapter"`
	State        State    `json:"state"`
	DepthBaseCM  *int     `json:"reported_depth_base_cm,omitempty"`
	DepthTopCM   *int     `json:"reported_depth_top_cm,omitempty"`
	OpenKM       *float64 `json:"open_km,omitempty"`
	TotalKM      *float64 `json:"total_km,omitempty"`
	OpenPistes   *int     `json:"open_pistes,omitempty"`
	TotalPistes  *int     `json:"total_pistes,omitempty"`
	OpenLifts    *int     `json:"open_lifts,omitempty"`
	TotalLifts   *int     `json:"total_lifts,omitempty"`
	RecentSnowCM *int     `json:"recent_snow_cm,omitempty"`
	SnowQuality  string   `json:"snow_quality,omitempty"`
	LastSnowDate string   `json:"last_snow_date,omitempty"`
	UpdatedAt    string   `json:"updated_at,omitempty"`
	Note         string   `json:"note,omitempty"`
}

func Fetch(ctx context.Context, client *httpcache.Client, r resorts.Resort) Report {
	adapter := strings.ToLower(strings.TrimSpace(r.Report.Adapter))
	if adapter == "" || adapter == "none" {
		return Report{Adapter: "none", State: StateNoReport, Note: "no plain-HTTP feed"}
	}

	var (
		rep Report
		err error
	)
	switch adapter {
	case "npy":
		rep, err = fetchNPy(ctx, client, r.Report.ID)
	case "pirineu365":
		rep, err = fetchPirineu365(ctx, client, r.Report.ID)
	case "baqueira":
		rep, err = fetchBaqueira(ctx, client)
	case "candanchu":
		rep, err = fetchCandanchu(ctx, client)
	case "astun":
		rep, err = fetchAstun(ctx, client)
	case "sierranevada":
		rep, err = fetchSierraNevada(ctx, client)
	case "aramon":
		rep, err = fetchAramon(ctx, client, r.Report.ID)
	case "grandvalira":
		rep, err = fetchGrandvalira(ctx, client, r.Report.URL)
	case "livigno":
		rep, err = fetchLivigno(ctx, client, r.Report.URL)
	case "bormio":
		rep, err = fetchBormio(ctx, client, r.Report.URL)
	case "lumiplan":
		rep, err = fetchLumiplan(ctx, client, r.Report.URL)
	case "altiservice":
		rep, err = fetchAltiservice(ctx, client, r.Report.URL)
	case "aten":
		rep, err = fetchATEN(ctx, client, r.Report.URL)
	default:
		return Report{Adapter: adapter, State: StateNoReport, Note: "unknown adapter"}
	}
	if err != nil {
		return Report{Adapter: adapter, State: StateError, Note: err.Error()}
	}
	rep.Adapter = adapter
	return rep
}

var (
	reIntFirst   = regexp.MustCompile(`\d+`)
	reFloatFirst = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
)

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }
func round1(v float64) float64    { return math.Round(v*10) / 10 }

func parseOptInt(s string) *int {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" || s == "—" {
		return nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &v
}

func parseOptFloat(s string) *float64 {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" || s == "-" || s == "—" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}
