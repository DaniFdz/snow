package openmeteo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
	"github.com/DaniFdz/snow-cli/internal/resorts"
)

const (
	ensembleBase     = "https://ensemble-api.open-meteo.com/v1/ensemble"
	forecastBase     = "https://api.open-meteo.com/v1/forecast"
	archiveBase      = "https://archive-api.open-meteo.com/v1/archive"
	glacierSuspectCM = 300.0
	ensembleTTL      = 3 * time.Hour
	forecastTTL      = 2 * time.Hour
	archiveTTL       = 30 * 24 * time.Hour
)

type ModelDistribution struct {
	Model             string   `json:"model"`
	Members           int      `json:"members"`
	MedianCM          float64  `json:"median_cm"`
	P10               float64  `json:"p10"`
	P20               float64  `json:"p20"`
	MaxCM             float64  `json:"max_cm"`
	CellDepthMedianCM *float64 `json:"model_cell_depth_median_cm,omitempty"`
	GridLat           float64  `json:"grid_lat"`
	GridLon           float64  `json:"grid_lon"`
}

type DeterministicSummary struct {
	SnowfallSumCM float64  `json:"snowfall_sum_cm"`
	TempMinC      *float64 `json:"temp_min_c,omitempty"`
	TempMaxC      *float64 `json:"temp_max_c,omitempty"`
}

type EnsembleForecast struct {
	StartDate       string                `json:"start_date"`
	EndDate         string                `json:"end_date"`
	ElevationM      int                   `json:"elevation_m"`
	ECMWF           *ModelDistribution    `json:"ecmwf,omitempty"`
	GFS             *ModelDistribution    `json:"gfs,omitempty"`
	Deterministic   *DeterministicSummary `json:"deterministic,omitempty"`
	Reliable        bool                  `json:"reliable"`
	ReliabilityNote string                `json:"reliability_note,omitempty"`
	OutOfRange      bool                  `json:"out_of_range,omitempty"`
}

type ClimatologyResult struct {
	WindowStart string  `json:"window_start"`
	WindowEnd   string  `json:"window_end"`
	StartYear   int     `json:"start_year"`
	EndYear     int     `json:"end_year"`
	Years       int     `json:"years"`
	MeanCM      float64 `json:"mean_cm"`
	MinYearCM   float64 `json:"min_year_cm"`
	MaxYearCM   float64 `json:"max_year_cm"`
	Suspect     bool    `json:"suspect"`
	SuspectNote string  `json:"suspect_note,omitempty"`
}

type RecentSnowfall struct {
	ElevationM int     `json:"elevation_m"`
	Last24hCM  float64 `json:"last_24h_cm"`
	Last7dCM   float64 `json:"last_7d_cm"`
}

func tzOrDefault(tz string) string {
	if strings.TrimSpace(tz) == "" {
		return "Europe/Madrid"
	}
	return tz
}

func FetchEnsembleModel(ctx context.Context, client *httpcache.Client, r resorts.Resort, altM int, model, startDate, endDate string) (*ModelDistribution, string, error) {
	if altM <= 0 {
		return nil, "", fmt.Errorf("elevation is required for snowfall forecasts")
	}
	u := fmt.Sprintf(
		"%s?latitude=%.4f&longitude=%.4f&elevation=%d&hourly=snowfall,snow_depth&models=%s&forecast_days=16&timezone=%s",
		ensembleBase, r.Lat, r.Lon, altM, url.QueryEscape(model), url.QueryEscape(tzOrDefault(r.Timezone)),
	)
	body, err := client.Get(ctx, u, nil, ensembleTTL)
	if err != nil {
		return nil, "", err
	}
	return parseEnsembleResponse(body, model, startDate, endDate)
}

func parseEnsembleResponse(body []byte, model, startDate, endDate string) (*ModelDistribution, string, error) {
	var raw struct {
		Latitude  float64                    `json:"latitude"`
		Longitude float64                    `json:"longitude"`
		Hourly    map[string]json.RawMessage `json:"hourly"`
		Error     bool                       `json:"error"`
		Reason    string                     `json:"reason"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, "", err
	}
	if raw.Error {
		return nil, "", fmt.Errorf("open-meteo ensemble: %s", raw.Reason)
	}
	var times []string
	if err := json.Unmarshal(raw.Hourly["time"], &times); err != nil {
		return nil, "", fmt.Errorf("parse hourly.time: %w", err)
	}
	if len(times) == 0 {
		return nil, "no ensemble timestamps", nil
	}
	firstDate, lastDate := "", ""
	for _, ts := range times {
		if len(ts) >= 10 {
			d := ts[:10]
			if firstDate == "" || d < firstDate {
				firstDate = d
			}
			if d > lastDate {
				lastDate = d
			}
		}
	}
	if firstDate == "" || startDate < firstDate || endDate > lastDate {
		return nil, fmt.Sprintf("window outside model range (%s..%s)", firstDate, lastDate), nil
	}
	var indices []int
	for i, ts := range times {
		if len(ts) >= 10 {
			d := ts[:10]
			if d >= startDate && d <= endDate {
				indices = append(indices, i)
			}
		}
	}
	if len(indices) == 0 {
		return nil, "no matching hours in window", nil
	}

	var freshTotals []float64
	var maxDepthsCM []float64
	var sampleSeries []*float64
	for k, v := range raw.Hourly {
		isSnow := k == "snowfall" || strings.HasPrefix(k, "snowfall_member")
		isDepth := k == "snow_depth" || strings.HasPrefix(k, "snow_depth_member")
		if !isSnow && !isDepth {
			continue
		}
		var series []*float64
		if err := json.Unmarshal(v, &series); err != nil {
			continue
		}
		if isSnow {
			if sampleSeries == nil {
				sampleSeries = series
			}
			sum := 0.0
			valid := 0
			for _, idx := range indices {
				if idx < len(series) && series[idx] != nil {
					sum += *series[idx]
					valid++
				}
			}
			if valid == len(indices) {
				freshTotals = append(freshTotals, sum)
			}
		} else {
			peak := 0.0
			hasAny := false
			for _, idx := range indices {
				if idx < len(series) && series[idx] != nil {
					if !hasAny || *series[idx] > peak {
						peak = *series[idx]
					}
					hasAny = true
				}
			}
			if hasAny {
				maxDepthsCM = append(maxDepthsCM, peak*100.0)
			}
		}
	}
	if len(freshTotals) == 0 {
		if lastComplete := lastCompleteDate(times, sampleSeries); lastComplete != "" {
			return nil, fmt.Sprintf("incomplete coverage (%s data ends %s)", model, lastComplete), nil
		}
		return nil, fmt.Sprintf("no valid %s data in window", model), nil
	}

	dist := summarizeDistribution(model, freshTotals, maxDepthsCM)
	dist.GridLat = raw.Latitude
	dist.GridLon = raw.Longitude
	return dist, "", nil
}

func lastCompleteDate(times []string, series []*float64) string {
	counts := make(map[string]int)
	for i, ts := range times {
		if len(ts) >= 10 && i < len(series) && series[i] != nil {
			counts[ts[:10]]++
		}
	}
	last := ""
	for d, n := range counts {
		if n >= 18 && d > last {
			last = d
		}
	}
	return last
}

func summarizeDistribution(model string, freshTotals, maxDepthsCM []float64) *ModelDistribution {
	p10Count, p20Count := 0, 0
	maxVal := 0.0
	for _, x := range freshTotals {
		if x >= 10.0 {
			p10Count++
		}
		if x >= 20.0 {
			p20Count++
		}
		if x > maxVal {
			maxVal = x
		}
	}
	n := float64(len(freshTotals))
	dist := &ModelDistribution{
		Model:    model,
		Members:  len(freshTotals),
		MedianCM: round1(median(freshTotals)),
		P10:      math.Round((float64(p10Count)/n)*1000) / 1000,
		P20:      math.Round((float64(p20Count)/n)*1000) / 1000,
		MaxCM:    round1(maxVal),
	}
	if len(maxDepthsCM) > 0 {
		v := round1(median(maxDepthsCM))
		dist.CellDepthMedianCM = &v
	}
	return dist
}

func CheckModelAgreement(ecmwf, gfs *ModelDistribution) (bool, string) {
	if ecmwf == nil && gfs == nil {
		return false, "no reliable forecast (no model data)"
	}
	if ecmwf == nil || gfs == nil {
		return false, "single model family only"
	}
	ecHasSnow := ecmwf.MedianCM >= 2.0 || ecmwf.P10 >= 0.20 || ecmwf.P20 >= 0.10
	gfsHasSnow := gfs.MedianCM >= 2.0 || gfs.P10 >= 0.20 || gfs.P20 >= 0.10
	ecDry := ecmwf.MedianCM < 0.5 && ecmwf.P10 < 0.05 && ecmwf.P20 == 0
	gfsDry := gfs.MedianCM < 0.5 && gfs.P10 < 0.05 && gfs.P20 == 0

	if (ecHasSnow && gfsDry) || (gfsHasSnow && ecDry) {
		return false, "no reliable forecast (ECMWF/GFS disagree)"
	}
	if (ecmwf.P20 >= 0.10 && gfs.P20 == 0 && gfs.MedianCM < 0.5) ||
		(gfs.P20 >= 0.10 && ecmwf.P20 == 0 && ecmwf.MedianCM < 0.5) {
		return false, "no reliable forecast (ECMWF/GFS disagree)"
	}
	diff := math.Abs(ecmwf.MedianCM - gfs.MedianCM)
	lo := math.Min(ecmwf.MedianCM, gfs.MedianCM)
	hi := math.Max(ecmwf.MedianCM, gfs.MedianCM)
	if diff >= 15.0 && (lo < 1.0 || hi/lo >= 3.0) {
		return false, "no reliable forecast (ECMWF/GFS diverge)"
	}
	return true, ""
}

func FetchEnsembleForecast(ctx context.Context, client *httpcache.Client, r resorts.Resort, altM int, startDate, endDate string, includeDeterministic bool) (*EnsembleForecast, error) {
	ec, oorReason, err := FetchEnsembleModel(ctx, client, r, altM, "ecmwf_ifs025", startDate, endDate)
	if err != nil {
		return nil, err
	}
	res := &EnsembleForecast{
		StartDate:  startDate,
		EndDate:    endDate,
		ElevationM: altM,
		ECMWF:      ec,
		OutOfRange: oorReason != "",
	}
	if oorReason != "" {
		res.ReliabilityNote = oorReason
		return res, nil
	}

	if gfs, gfsOOR, gfsErr := FetchEnsembleModel(ctx, client, r, altM, "gfs025", startDate, endDate); gfsErr == nil && gfsOOR == "" {
		res.GFS = gfs
	}
	res.Reliable, res.ReliabilityNote = CheckModelAgreement(res.ECMWF, res.GFS)

	if includeDeterministic {
		if det, err := FetchDeterministicWindow(ctx, client, r, altM, startDate, endDate); err == nil {
			res.Deterministic = det
		}
	}
	return res, nil
}

func FetchDeterministicWindow(ctx context.Context, client *httpcache.Client, r resorts.Resort, altM int, startDate, endDate string) (*DeterministicSummary, error) {
	if altM <= 0 {
		return nil, fmt.Errorf("elevation is required")
	}
	u := fmt.Sprintf(
		"%s?latitude=%.4f&longitude=%.4f&elevation=%d&daily=snowfall_sum,temperature_2m_max,temperature_2m_min&models=best_match&forecast_days=16&timezone=%s",
		forecastBase, r.Lat, r.Lon, altM, url.QueryEscape(tzOrDefault(r.Timezone)),
	)
	body, err := client.Get(ctx, u, nil, forecastTTL)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Daily struct {
			Time        []string   `json:"time"`
			SnowfallSum []*float64 `json:"snowfall_sum"`
			TempMin     []*float64 `json:"temperature_2m_min"`
			TempMax     []*float64 `json:"temperature_2m_max"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	sum := 0.0
	var minT, maxT *float64
	found := false
	for i, d := range resp.Daily.Time {
		if d < startDate || d > endDate {
			continue
		}
		found = true
		if i < len(resp.Daily.SnowfallSum) && resp.Daily.SnowfallSum[i] != nil {
			sum += *resp.Daily.SnowfallSum[i]
		}
		if i < len(resp.Daily.TempMin) && resp.Daily.TempMin[i] != nil {
			v := *resp.Daily.TempMin[i]
			if minT == nil || v < *minT {
				c := v
				minT = &c
			}
		}
		if i < len(resp.Daily.TempMax) && resp.Daily.TempMax[i] != nil {
			v := *resp.Daily.TempMax[i]
			if maxT == nil || v > *maxT {
				c := v
				maxT = &c
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("no deterministic days in %s..%s", startDate, endDate)
	}
	return &DeterministicSummary{
		SnowfallSumCM: round1(sum),
		TempMinC:      minT,
		TempMaxC:      maxT,
	}, nil
}

func FetchRecentSnowfall(ctx context.Context, client *httpcache.Client, r resorts.Resort, altM int) (*RecentSnowfall, error) {
	if altM <= 0 {
		return nil, fmt.Errorf("elevation is required")
	}
	u := fmt.Sprintf(
		"%s?latitude=%.4f&longitude=%.4f&elevation=%d&daily=snowfall_sum&models=best_match&past_days=7&forecast_days=1&timezone=%s",
		forecastBase, r.Lat, r.Lon, altM, url.QueryEscape(tzOrDefault(r.Timezone)),
	)
	body, err := client.Get(ctx, u, nil, forecastTTL)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Daily struct {
			Time        []string   `json:"time"`
			SnowfallSum []*float64 `json:"snowfall_sum"`
		} `json:"daily"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	n := len(resp.Daily.SnowfallSum)
	if n == 0 {
		return nil, fmt.Errorf("empty daily snowfall response")
	}
	// Exclude the trailing forecast day (today) when summing completed past days.
	past := resp.Daily.SnowfallSum
	if n > 1 {
		past = resp.Daily.SnowfallSum[:n-1]
	}
	sum7 := 0.0
	for _, v := range past {
		if v != nil {
			sum7 += *v
		}
	}
	last24 := 0.0
	if last := past[len(past)-1]; last != nil {
		last24 = *last
	}
	return &RecentSnowfall{
		ElevationM: altM,
		Last24hCM:  round1(last24),
		Last7dCM:   round1(sum7),
	}, nil
}

func FetchClimatology(ctx context.Context, client *httpcache.Client, r resorts.Resort, altM int, startMMDD, endMMDD string, startYear, endYear int) (*ClimatologyResult, error) {
	if altM <= 0 {
		return nil, fmt.Errorf("elevation is required")
	}
	startDate := fmt.Sprintf("%04d-%s", startYear, startMMDD)
	endDate := fmt.Sprintf("%04d-%s", endYear, endMMDD)
	if startMMDD > endMMDD {
		endDate = fmt.Sprintf("%04d-%s", endYear+1, endMMDD)
	}
	todayStr := time.Now().Format("2006-01-02")
	if endDate > todayStr {
		endDate = todayStr
	}
	if startDate > endDate {
		return nil, fmt.Errorf("climatology span %s..%s is in the future", startDate, endDate)
	}
	u := fmt.Sprintf(
		"%s?latitude=%.4f&longitude=%.4f&elevation=%d&start_date=%s&end_date=%s&daily=snow_depth_mean&timezone=%s",
		archiveBase, r.Lat, r.Lon, altM, startDate, endDate, url.QueryEscape(tzOrDefault(r.Timezone)),
	)
	body, err := client.Get(ctx, u, nil, archiveTTL)
	if err != nil {
		return nil, err
	}
	return parseClimatologyResponse(body, startMMDD, endMMDD, startYear, endYear)
}

func expectedWindowDays(startMMDD, endMMDD string) int {
	s, err1 := time.Parse("2006-01-02", "2024-"+startMMDD)
	eYear := "2024"
	if startMMDD > endMMDD {
		eYear = "2025"
	}
	e, err2 := time.Parse("2006-01-02", eYear+"-"+endMMDD)
	if err1 != nil || err2 != nil {
		return 1
	}
	days := int(e.Sub(s).Hours()/24) + 1
	if startMMDD <= "02-29" && (endMMDD >= "02-29" || startMMDD > endMMDD) && days > 1 {
		days--
	}
	return days
}

func parseClimatologyResponse(body []byte, startMMDD, endMMDD string, startYear, endYear int) (*ClimatologyResult, error) {
	var resp struct {
		Daily struct {
			Time          []string   `json:"time"`
			SnowDepthMean []*float64 `json:"snow_depth_mean"`
		} `json:"daily"`
		Error  bool   `json:"error"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	if resp.Error {
		return nil, fmt.Errorf("open-meteo archive: %s", resp.Reason)
	}

	wraps := startMMDD > endMMDD
	bySeason := make(map[int][]float64)
	for i, d := range resp.Daily.Time {
		if len(d) < 10 || i >= len(resp.Daily.SnowDepthMean) || resp.Daily.SnowDepthMean[i] == nil {
			continue
		}
		mmdd := d[5:10]
		inWindow := false
		if !wraps {
			inWindow = mmdd >= startMMDD && mmdd <= endMMDD
		} else {
			inWindow = mmdd >= startMMDD || mmdd <= endMMDD
		}
		if !inWindow {
			continue
		}
		yr := 0
		fmt.Sscanf(d[:4], "%d", &yr)
		seasonKey := yr
		if wraps && mmdd >= startMMDD {
			seasonKey = yr + 1
		}
		bySeason[seasonKey] = append(bySeason[seasonKey], *resp.Daily.SnowDepthMean[i]*100.0)
	}
	if len(bySeason) == 0 {
		return nil, fmt.Errorf("no ERA5 archive data in window %s..%s", startMMDD, endMMDD)
	}

	minDays := expectedWindowDays(startMMDD, endMMDD)
	var yearMeans []float64
	for _, vals := range bySeason {
		if len(vals) < minDays {
			continue
		}
		sum := 0.0
		for _, v := range vals {
			sum += v
		}
		yearMeans = append(yearMeans, sum/float64(len(vals)))
	}
	if len(yearMeans) == 0 {
		return nil, fmt.Errorf("no complete ERA5 seasons in window %s..%s", startMMDD, endMMDD)
	}
	sort.Float64s(yearMeans)
	total := 0.0
	for _, v := range yearMeans {
		total += v
	}
	mean := total / float64(len(yearMeans))
	res := &ClimatologyResult{
		WindowStart: startMMDD,
		WindowEnd:   endMMDD,
		StartYear:   startYear,
		EndYear:     endYear,
		Years:       len(yearMeans),
		MeanCM:      round1(mean),
		MinYearCM:   round1(yearMeans[0]),
		MaxYearCM:   round1(yearMeans[len(yearMeans)-1]),
	}
	if mean > glacierSuspectCM {
		res.Suspect = true
		res.SuspectNote = fmt.Sprintf("ERA5 glacier cell (>%.0f cm mean)", glacierSuspectCM)
	}
	return res, nil
}

func median(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2.0
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
