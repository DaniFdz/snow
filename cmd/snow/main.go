package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/DaniFdz/snow/internal/httpcache"
	"github.com/DaniFdz/snow/internal/openmeteo"
	"github.com/DaniFdz/snow/internal/osrm"
	"github.com/DaniFdz/snow/internal/reports"
	"github.com/DaniFdz/snow/internal/resorts"
)

var version = "dev"

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(stdout)
		return nil
	}
	if args[0] == "-v" || args[0] == "--version" || args[0] == "version" {
		fmt.Fprintf(stdout, "snow %s\n", version)
		return nil
	}

	cmd, rest := args[0], args[1:]
	switch cmd {
	case "list":
		return runList(rest, stdout)
	case "status":
		return runStatus(ctx, rest, stdout, stderr)
	case "forecast":
		return runForecast(ctx, rest, stdout)
	case "climatology", "clim":
		return runClimatology(ctx, rest, stdout)
	case "compare":
		return runCompare(ctx, rest, stdout, stderr)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `snow — ski-station snow status, ensemble forecasts, climatology, and trip comparison

Usage:
  snow <command> [flags] [resort...]

Commands:
  status        Official live snow report (open/closed/no_report) + recent 7-day snowfall
  forecast      Probabilistic snowfall forecast (ECMWF 51 + GFS 31 ensembles, max 16 days)
  climatology   Multi-year ERA5 snow depth baseline for a calendar window (alias: clim)
  compare       Rank resorts by snow, live status, lift-pass price, and driving time (--from)
  list          List resorts configured in resorts.json

Common flags:
  --country     Filter by ISO country code (comma-separated, e.g. ES,AD)
  --region      Filter by region substring (e.g. Pyrenees, Alps)
  --elevation   Altitude for snowfall queries: base, mid (default), top, or meters
  --resorts     Path to custom resorts.json (defaults to embedded catalog)
  --no-cache    Bypass disk cache
  --json        Output machine-readable JSON
`)
}

type commonFlags struct {
	country   string
	region    string
	elevation string
	resorts   string
	noCache   bool
	asJSON    bool
}

func registerCommonFlags(fs *flag.FlagSet) *commonFlags {
	cf := &commonFlags{}
	fs.StringVar(&cf.country, "country", "", "Filter by country codes (e.g. ES,AD)")
	fs.StringVar(&cf.region, "region", "", "Filter by region substring (e.g. Pyrenees)")
	fs.StringVar(&cf.elevation, "elevation", "mid", "Elevation for snowfall: base, mid, top, or meters")
	fs.StringVar(&cf.resorts, "resorts", "", "Path to custom resorts.json")
	fs.BoolVar(&cf.noCache, "no-cache", false, "Bypass disk cache")
	fs.BoolVar(&cf.asJSON, "json", false, "Output JSON")
	return cf
}

func loadFilteredResorts(cf *commonFlags, positional []string) ([]resorts.Resort, error) {
	all, err := resorts.Load(cf.resorts)
	if err != nil {
		return nil, err
	}
	var countries []string
	if cf.country != "" {
		countries = []string{cf.country}
	}
	filtered := resorts.Filter(all, positional, countries, cf.region)
	if len(filtered) == 0 {
		return nil, fmt.Errorf("no resorts matched filters")
	}
	return filtered, nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func runList(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	cf := registerCommonFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	list, err := loadFilteredResorts(cf, fs.Args())
	if err != nil {
		return err
	}
	if cf.asJSON {
		return writeJSON(stdout, list)
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tCOUNTRY\tREGION\tALT (BASE/MID/TOP)\tKM\tPASS\tREPORT")
	for _, r := range list {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d/%d/%d m\t%d\t€%d\t%s\n",
			r.ID, r.Name, r.Country, r.Region, r.AltBase, r.AltMid, r.AltTop, r.PisteKM, r.PassEUR, r.Report.Adapter)
	}
	return tw.Flush()
}

type StatusRow struct {
	Resort resorts.Resort            `json:"resort"`
	Report reports.Report            `json:"report"`
	Recent *openmeteo.RecentSnowfall `json:"recent_snowfall,omitempty"`
	Error  string                    `json:"error,omitempty"`
}

func runStatus(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	cf := registerCommonFlags(fs)
	noRecent := fs.Bool("no-recent", false, "Skip Open-Meteo 7-day snowfall query")
	if err := fs.Parse(args); err != nil {
		return err
	}
	list, err := loadFilteredResorts(cf, fs.Args())
	if err != nil {
		return err
	}
	if !*noRecent {
		if _, err := list[0].ResolveElevation(cf.elevation); err != nil {
			return err
		}
	}
	client := httpcache.New(cf.noCache)
	rows := make([]StatusRow, 0, len(list))
	for _, r := range list {
		rep := reports.Fetch(ctx, client, r)
		row := StatusRow{Resort: r, Report: rep}
		if !*noRecent {
			alt, err := r.ResolveElevation(cf.elevation)
			if err != nil {
				row.Error = err.Error()
			} else if rec, err := openmeteo.FetchRecentSnowfall(ctx, client, r, alt); err == nil {
				row.Recent = rec
			} else {
				fmt.Fprintf(stderr, "warn: %s recent snowfall: %v\n", r.ID, err)
			}
		}
		rows = append(rows, row)
	}

	if cf.asJSON {
		return writeJSON(stdout, rows)
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "RESORT\tSTATE\tDEPTH (cm)\tOPEN KM\tLIFTS\t7D SNOW*\tUPDATED / NOTE")
	for _, row := range rows {
		rep := row.Report
		recentStr := "—"
		if row.Recent != nil {
			recentStr = fmt.Sprintf("%.1f cm", row.Recent.Last7dCM)
		}
		var parts []string
		if rep.UpdatedAt != "" {
			parts = append(parts, rep.UpdatedAt)
		} else if rep.LastSnowDate != "" {
			if rep.RecentSnowCM != nil {
				parts = append(parts, fmt.Sprintf("last snow %d cm (%s)", *rep.RecentSnowCM, rep.LastSnowDate))
			} else {
				parts = append(parts, "last snow "+rep.LastSnowDate)
			}
		}
		if rep.Note != "" {
			parts = append(parts, rep.Note)
		}
		if row.Error != "" {
			parts = append(parts, "error: "+row.Error)
		}
		meta := "—"
		if len(parts) > 0 {
			meta = strings.Join(parts, " · ")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			row.Resort.Name, rep.State, fmtDepth(rep), fmtOpenKM(rep, row.Resort.PisteKM), fmtLifts(rep), recentStr, meta)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "\n*7D SNOW = Open-Meteo model snowfall at resort elevation (last 7 complete days, excluding today; not measured piste depth). States: open / closed / no_report / error.")
	return nil
}

type ForecastRow struct {
	Resort   resorts.Resort              `json:"resort"`
	Forecast *openmeteo.EnsembleForecast `json:"forecast,omitempty"`
	Error    string                      `json:"error,omitempty"`
}

func runForecast(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("forecast", flag.ContinueOnError)
	cf := registerCommonFlags(fs)
	days := fs.Int("days", 7, "Number of days ahead (1-16) when --from/--to not given")
	fromDate := fs.String("from", "", "Window start date (YYYY-MM-DD)")
	toDate := fs.String("to", "", "Window end date (YYYY-MM-DD)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	startDate, endDate, includeDet, err := resolveForecastWindow(*fromDate, *toDate, *days, time.Now())
	if err != nil {
		return err
	}
	list, err := loadFilteredResorts(cf, fs.Args())
	if err != nil {
		return err
	}
	if _, err := list[0].ResolveElevation(cf.elevation); err != nil {
		return err
	}

	client := httpcache.New(cf.noCache)
	rows := make([]ForecastRow, 0, len(list))
	for _, r := range list {
		alt, err := r.ResolveElevation(cf.elevation)
		if err != nil {
			rows = append(rows, ForecastRow{Resort: r, Error: err.Error()})
			continue
		}
		fc, err := openmeteo.FetchEnsembleForecast(ctx, client, r, alt, startDate, endDate, includeDet)
		if err != nil {
			rows = append(rows, ForecastRow{Resort: r, Error: err.Error()})
			continue
		}
		rows = append(rows, ForecastRow{Resort: r, Forecast: fc})
	}

	if cf.asJSON {
		return writeJSON(stdout, rows)
	}
	fmt.Fprintf(stdout, "Snowfall forecast %s -> %s (ECMWF + GFS ensembles)\n\n", startDate, endDate)
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	if includeDet {
		fmt.Fprintln(tw, "RESORT\tALT\tEC MED\tP>=10\tP>=20\tMAX\tGFS MED\tDET\tCELL DEPTH*\tRELIABILITY")
	} else {
		fmt.Fprintln(tw, "RESORT\tALT\tEC MED\tP>=10\tP>=20\tMAX\tGFS MED\tCELL DEPTH*\tRELIABILITY")
	}
	cellGroups := make(map[string][]string)
	for _, row := range rows {
		if row.Error != "" {
			if includeDet {
				fmt.Fprintf(tw, "%s\t—\t—\t—\t—\t—\t—\t—\t—\terror: %s\n", row.Resort.Name, row.Error)
			} else {
				fmt.Fprintf(tw, "%s\t—\t—\t—\t—\t—\t—\t—\terror: %s\n", row.Resort.Name, row.Error)
			}
			continue
		}
		fc := row.Forecast
		if fc.OutOfRange {
			if includeDet {
				fmt.Fprintf(tw, "%s\t%dm\t—\t—\t—\t—\t—\t—\t—\t%s\n", row.Resort.Name, fc.ElevationM, fc.ReliabilityNote)
			} else {
				fmt.Fprintf(tw, "%s\t%dm\t—\t—\t—\t—\t—\t—\t%s\n", row.Resort.Name, fc.ElevationM, fc.ReliabilityNote)
			}
			continue
		}
		ec := fc.ECMWF
		gfsStr := "—"
		if fc.GFS != nil {
			gfsStr = fmt.Sprintf("%.1f cm", fc.GFS.MedianCM)
		}
		depthStr := "—"
		if ec.CellDepthMedianCM != nil {
			depthStr = fmt.Sprintf("%.0f cm", *ec.CellDepthMedianCM)
		}
		rel := "ok"
		if !fc.Reliable {
			rel = strings.ToUpper(fc.ReliabilityNote)
		}
		if ec != nil {
			cellKey := fmt.Sprintf("%.2f,%.2f", ec.GridLat, ec.GridLon)
			cellGroups[cellKey] = append(cellGroups[cellKey], row.Resort.Name)
		}
		if includeDet {
			detStr := "—"
			if fc.Deterministic != nil {
				detStr = fmt.Sprintf("%.1f cm", fc.Deterministic.SnowfallSumCM)
			}
			fmt.Fprintf(tw, "%s\t%dm\t%.1f cm\t%.0f%%\t%.0f%%\t%.0f cm\t%s\t%s\t%s\t%s\n",
				row.Resort.Name, fc.ElevationM, ec.MedianCM, ec.P10*100, ec.P20*100, ec.MaxCM, gfsStr, detStr, depthStr, rel)
		} else {
			fmt.Fprintf(tw, "%s\t%dm\t%.1f cm\t%.0f%%\t%.0f%%\t%.0f cm\t%s\t%s\t%s\n",
				row.Resort.Name, fc.ElevationM, ec.MedianCM, ec.P10*100, ec.P20*100, ec.MaxCM, gfsStr, depthStr, rel)
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "\n*CELL DEPTH = Open-Meteo coarse grid-cell snow_depth (ignores elevation; order of magnitude only, NOT piste depth).")
	if !includeDet {
		fmt.Fprintln(stdout, "Deterministic snowfall omitted past 7-day horizon; use ensemble median + P>=10/P>=20.")
	}
	var merged []string
	for _, names := range cellGroups {
		if len(names) > 1 {
			merged = append(merged, strings.Join(names, " + "))
		}
	}
	sort.Strings(merged)
	if len(merged) > 0 {
		fmt.Fprintf(stdout, "Shared ~0.25° model grid cells (same grid cell; snowfall still varies with requested elevation): %s\n", strings.Join(merged, "; "))
	}
	return nil
}

func resolveForecastWindow(fromStr, toStr string, days int, now time.Time) (string, string, bool, error) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	maxEnd := today.AddDate(0, 0, 15)
	if fromStr != "" || toStr != "" {
		if fromStr == "" || toStr == "" {
			return "", "", false, fmt.Errorf("both --from and --to must be provided together (YYYY-MM-DD)")
		}
		s, err := time.Parse("2006-01-02", fromStr)
		if err != nil {
			return "", "", false, fmt.Errorf("invalid --from date %q: %w", fromStr, err)
		}
		e, err := time.Parse("2006-01-02", toStr)
		if err != nil {
			return "", "", false, fmt.Errorf("invalid --to date %q: %w", toStr, err)
		}
		if e.Before(s) {
			return "", "", false, fmt.Errorf("--to (%s) is before --from (%s)", toStr, fromStr)
		}
		if e.After(maxEnd) {
			return "", "", false, fmt.Errorf("--to (%s) exceeds 16-day ensemble horizon (max %s)", toStr, maxEnd.Format("2006-01-02"))
		}
		horizonDays := int(e.Sub(today).Hours()/24) + 1
		return fromStr, toStr, horizonDays <= 7, nil
	}
	if days < 1 || days > 16 {
		return "", "", false, fmt.Errorf("--days must be between 1 and 16 (got %d)", days)
	}
	start := today.Format("2006-01-02")
	end := today.AddDate(0, 0, days-1).Format("2006-01-02")
	return start, end, days <= 7, nil
}

type ClimatologyRow struct {
	Resort      resorts.Resort               `json:"resort"`
	Climatology *openmeteo.ClimatologyResult `json:"climatology,omitempty"`
	Error       string                       `json:"error,omitempty"`
}

func runClimatology(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("climatology", flag.ContinueOnError)
	cf := registerCommonFlags(fs)
	window := fs.String("window", "", "Calendar window MM-DD..MM-DD (default: next 10 days)")
	years := fs.String("years", "2015..2025", "Year span YYYY..YYYY")
	if err := fs.Parse(args); err != nil {
		return err
	}
	startMMDD, endMMDD, err := parseMMDDWindow(*window, time.Now())
	if err != nil {
		return err
	}
	startYear, endYear, err := parseYearSpan(*years)
	if err != nil {
		return err
	}
	list, err := loadFilteredResorts(cf, fs.Args())
	if err != nil {
		return err
	}
	if _, err := list[0].ResolveElevation(cf.elevation); err != nil {
		return err
	}
	client := httpcache.New(cf.noCache)
	rows := make([]ClimatologyRow, 0, len(list))
	for _, r := range list {
		alt, err := r.ResolveElevation(cf.elevation)
		if err != nil {
			rows = append(rows, ClimatologyRow{Resort: r, Error: err.Error()})
			continue
		}
		clim, err := openmeteo.FetchClimatology(ctx, client, r, alt, startMMDD, endMMDD, startYear, endYear)
		if err != nil {
			rows = append(rows, ClimatologyRow{Resort: r, Error: err.Error()})
			continue
		}
		rows = append(rows, ClimatologyRow{Resort: r, Climatology: clim})
	}
	if cf.asJSON {
		return writeJSON(stdout, rows)
	}
	fmt.Fprintf(stdout, "ERA5 snow-depth climatology %s..%s (%d-%d)\n\n", startMMDD, endMMDD, startYear, endYear)
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "RESORT\tYEARS\tMEAN CELL DEPTH*\tMIN-MAX YR\tNOTE")
	for _, row := range rows {
		if row.Error != "" {
			fmt.Fprintf(tw, "%s\t—\t—\t—\terror: %s\n", row.Resort.Name, row.Error)
			continue
		}
		c := row.Climatology
		note := "—"
		if c.Suspect {
			note = "SUSPECT: " + c.SuspectNote
		}
		fmt.Fprintf(tw, "%s\t%d\t%.0f cm\t%.0f-%.0f cm\t%s\n",
			row.Resort.Name, c.Years, c.MeanCM, c.MinYearCM, c.MaxYearCM, note)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "\n*ERA5 grid-cell snow_depth_mean; compare against Open-Meteo forecast cell depth (same grid bias), not piste depth.")
	return nil
}

func parseMMDDWindow(spec string, now time.Time) (string, string, error) {
	if strings.TrimSpace(spec) == "" {
		return now.Format("01-02"), now.AddDate(0, 0, 9).Format("01-02"), nil
	}
	parts := strings.Split(spec, "..")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid --window %q (expected MM-DD..MM-DD)", spec)
	}
	for _, p := range parts {
		if _, err := time.Parse("01-02", strings.TrimSpace(p)); err != nil {
			return "", "", fmt.Errorf("invalid MM-DD %q: %w", p, err)
		}
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

func parseYearSpan(spec string) (int, int, error) {
	parts := strings.Split(spec, "..")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid --years %q (expected YYYY..YYYY)", spec)
	}
	s, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	e, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || s > e || s < 1950 {
		return 0, 0, fmt.Errorf("invalid --years %q", spec)
	}
	return s, e, nil
}

type CompareRow struct {
	Resort   resorts.Resort              `json:"resort"`
	Report   reports.Report              `json:"report"`
	Forecast *openmeteo.EnsembleForecast `json:"forecast,omitempty"`
	Drive    *osrm.Route                 `json:"drive,omitempty"`
	Error    string                      `json:"error,omitempty"`
}

func runCompare(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	cf := registerCommonFlags(fs)
	origin := fs.String("from", "", "Origin city or lat,lon (required)")
	days := fs.Int("days", 7, "Forecast days (1-16)")
	startFlag := fs.String("start", "", "Forecast start date (YYYY-MM-DD)")
	endFlag := fs.String("end", "", "Forecast end date (YYYY-MM-DD)")
	sortBy := fs.String("sort", "snow", "Sort order: snow, drive, open, price")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*origin) == "" {
		return fmt.Errorf("--from <place|lat,lon> is required")
	}
	startDate, endDate, includeDet, err := resolveForecastWindow(*startFlag, *endFlag, *days, time.Now())
	if err != nil {
		return err
	}
	list, err := loadFilteredResorts(cf, fs.Args())
	if err != nil {
		return err
	}
	if _, err := list[0].ResolveElevation(cf.elevation); err != nil {
		return err
	}
	client := httpcache.New(cf.noCache)
	place, err := resorts.ResolveOrigin(ctx, client, *origin)
	if err != nil {
		return err
	}

	rows := make([]CompareRow, 0, len(list))
	for _, r := range list {
		rep := reports.Fetch(ctx, client, r)
		row := CompareRow{Resort: r, Report: rep}
		alt, err := r.ResolveElevation(cf.elevation)
		if err != nil {
			row.Error = err.Error()
		} else if fc, err := openmeteo.FetchEnsembleForecast(ctx, client, r, alt, startDate, endDate, includeDet); err == nil {
			row.Forecast = fc
		} else {
			row.Error = err.Error()
			fmt.Fprintf(stderr, "warn: %s forecast: %v\n", r.ID, err)
		}
		dLat, dLon := r.DrivingCoords()
		if route, err := osrm.FetchRoute(ctx, client, place.Lat, place.Lon, dLat, dLon); err == nil {
			row.Drive = route
		} else {
			fmt.Fprintf(stderr, "warn: %s route: %v\n", r.ID, err)
		}
		rows = append(rows, row)
	}

	sortCompareRows(rows, *sortBy)

	if cf.asJSON {
		return writeJSON(stdout, struct {
			Origin    resorts.Place `json:"origin"`
			StartDate string        `json:"start_date"`
			EndDate   string        `json:"end_date"`
			Resorts   []CompareRow  `json:"resorts"`
		}{Origin: place, StartDate: startDate, EndDate: endDate, Resorts: rows})
	}

	fmt.Fprintf(stdout, "Compare from %s (%.2f, %.2f) | forecast %s -> %s\n\n", place.Name, place.Lat, place.Lon, startDate, endDate)
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "RESORT\tSTATE\tDEPTH\tOPEN KM\tEC MED\tP>=10\tGFS\tDRIVE (free-flow*)\tPASS")
	for _, row := range rows {
		ecMed, p10, gfs := "—", "—", "—"
		if row.Forecast != nil && !row.Forecast.OutOfRange && row.Forecast.ECMWF != nil {
			if !row.Forecast.Reliable {
				ecMed = "UNRELIABLE"
			} else {
				ecMed = fmt.Sprintf("%.1f cm", row.Forecast.ECMWF.MedianCM)
			}
			p10 = fmt.Sprintf("%.0f%%", row.Forecast.ECMWF.P10*100)
			if row.Forecast.GFS != nil {
				gfs = fmt.Sprintf("%.1f cm", row.Forecast.GFS.MedianCM)
			}
		}
		driveStr := "—"
		if row.Drive != nil {
			driveStr = fmt.Sprintf("%s (%.0f km)", fmtDuration(row.Drive.DurationMin), row.Drive.DistanceKM)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t€%d\n",
			row.Resort.Name, row.Report.State, fmtDepth(row.Report), fmtOpenKM(row.Report, row.Resort.PisteKM),
			ecMed, p10, gfs, driveStr, row.Resort.PassEUR)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "\n*OSRM free-flow driving time (no traffic, no tolls). UNRELIABLE = ECMWF and GFS disagree.")
	return nil
}

func sortCompareRows(rows []CompareRow, by string) {
	switch strings.ToLower(strings.TrimSpace(by)) {
	case "drive":
		sort.SliceStable(rows, func(i, j int) bool {
			di, dj := 1<<30, 1<<30
			if rows[i].Drive != nil {
				di = rows[i].Drive.DurationMin
			}
			if rows[j].Drive != nil {
				dj = rows[j].Drive.DurationMin
			}
			return di < dj
		})
	case "open":
		sort.SliceStable(rows, func(i, j int) bool {
			ki, kj := -1.0, -1.0
			if rows[i].Report.OpenKM != nil {
				ki = *rows[i].Report.OpenKM
			}
			if rows[j].Report.OpenKM != nil {
				kj = *rows[j].Report.OpenKM
			}
			return ki > kj
		})
	case "price":
		sort.SliceStable(rows, func(i, j int) bool {
			return rows[i].Resort.PassEUR < rows[j].Resort.PassEUR
		})
	default:
		sort.SliceStable(rows, func(i, j int) bool {
			si, sj := -1.0, -1.0
			if rows[i].Forecast != nil && rows[i].Forecast.Reliable && rows[i].Forecast.ECMWF != nil {
				si = rows[i].Forecast.ECMWF.MedianCM
			}
			if rows[j].Forecast != nil && rows[j].Forecast.Reliable && rows[j].Forecast.ECMWF != nil {
				sj = rows[j].Forecast.ECMWF.MedianCM
			}
			return si > sj
		})
	}
}

func fmtDepth(rep reports.Report) string {
	if rep.DepthBaseCM == nil && rep.DepthTopCM == nil {
		return "—"
	}
	if rep.DepthBaseCM != nil && rep.DepthTopCM != nil {
		if *rep.DepthBaseCM == *rep.DepthTopCM {
			return fmt.Sprintf("%d", *rep.DepthBaseCM)
		}
		return fmt.Sprintf("%d-%d", *rep.DepthBaseCM, *rep.DepthTopCM)
	}
	if rep.DepthTopCM != nil {
		return fmt.Sprintf("%d", *rep.DepthTopCM)
	}
	return fmt.Sprintf("%d", *rep.DepthBaseCM)
}

func fmtOpenKM(rep reports.Report, catalogKM int) string {
	if rep.OpenKM == nil {
		return "—"
	}
	total := float64(catalogKM)
	if rep.TotalKM != nil && *rep.TotalKM > 0 {
		total = *rep.TotalKM
	}
	if total > 0 {
		return fmt.Sprintf("%.1f/%.0f", *rep.OpenKM, total)
	}
	return fmt.Sprintf("%.1f", *rep.OpenKM)
}

func fmtLifts(rep reports.Report) string {
	if rep.OpenLifts == nil {
		return "—"
	}
	if rep.TotalLifts != nil && *rep.TotalLifts > 0 {
		return fmt.Sprintf("%d/%d", *rep.OpenLifts, *rep.TotalLifts)
	}
	return fmt.Sprintf("%d", *rep.OpenLifts)
}

func fmtDuration(min int) string {
	h := min / 60
	m := min % 60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh%02dm", h, m)
}
