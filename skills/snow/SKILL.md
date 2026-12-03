---
name: snow
description: >
  Check ski resort open status, measured snow depth, recent snowfall,
  probabilistic snowfall forecasts (ECMWF + GFS ensembles up to 16 days), ERA5
  snow-depth climatology, and OSRM driving-time comparisons via the snow Go CLI.
  Use when the user asks about ski conditions, snow accumulation, upcoming snow
  forecasts, whether a winter is above or below average, or which resort to pick
  for a ski trip.
---

# snow CLI

`snow` queries official ski-resort reports, Open-Meteo ensemble/deterministic/ERA5 APIs, and OSRM driving routes over plain HTTP with local disk caching and no API keys.

Install this skill with `npx skills add DaniFdz/snow-cli --skill snow`.

## Installing and running

Verify that `snow` is installed and available (`snow --version`). If it is not, install it from `github.com/DaniFdz/snow-cli` with `curl -fsSL https://raw.githubusercontent.com/DaniFdz/snow-cli/main/scripts/install.sh | sh`, with `go install github.com/DaniFdz/snow-cli/cmd/snow@latest`, or with `go build -o snow ./cmd/snow` in a checkout.

`snow skill` prints this file as Markdown from the binary, so it works offline and in any directory.

Use `--json` on data commands when you parse, rank, or summarize results. Omit it for formatted tables.

## Where flags go

Every command accepts its flags before the command name or among the resort names:

```sh
snow --json forecast --days 7 baqueira
snow forecast baqueira --days 7 formigal --json
```

A flag that takes a value consumes exactly one following argument unless you write `=`, even when that argument looks like a command or another flag. Write boolean flags as `--json`, `--json=true`, or `--json=false`, not `--json false`. The last setting wins. A standalone `--` ends flag parsing.

## Help and errors

`snow --help` lists the commands. Use `snow <command> --help` for the command's flags, defaults, and an example. Help is text even when `--json` is set.

When a command fails in JSON mode, `snow` writes one `{"error":"..."}` object to stdout and exits 1, with no usage text on stderr. This covers arguments that fail before the `--json` flag is read and unknown command names. Without JSON mode, errors go to stderr.

## Commands

### 1. Discover configured resorts

```sh
snow list --json
snow list --country ES,AD
snow list --region Pyrenees
```

Use this first to find exact resort IDs (substring matching also works, such as `baqueira`, `formigal`, `grandvalira`) and see which resorts have live official report adapters versus `"none"`.

### 2. Official live status and recent snowfall

```sh
snow status --json baqueira formigal grandvalira
snow status --json --country ES,AD
snow status --no-recent --json luz-ardiden livigno
```

Returns each resort's `report` (official station report) and `recent_snowfall` (Open-Meteo model snowfall over the last 7 complete days at resort elevation, excluding today). Pass `--no-recent` if you only need official station status.

### 3. Snowfall probability forecast (up to 16 days)

```sh
snow forecast --json --days 7 formigal baqueira grandvalira
snow forecast --json --days 10 --country ES,AD
snow forecast --json --from 2026-12-05 --to 2026-12-08 --region Pyrenees
snow forecast --json --elevation top --days 5 baqueira
```

Queries both `ecmwf_ifs025` (51 members) and `gfs025` (31 members) at explicit resort elevation (`mid` by default; accepts `base`, `mid`, `top`, or integer meters like `2200`). Deterministic snowfall (`best_match`) is included only when the window ends within 7 days and is omitted past 7 days.

### 4. Historical ERA5 snow-depth baseline

```sh
snow climatology --json --window 12-01..12-10 formigal baqueira chamonix
snow clim --json --window 12-20..01-05 --years 2015..2025 grand-tourmalet
```

Computes the multi-year mean, minimum year, and maximum year of ERA5 `snow_depth_mean` for the requested `MM-DD..MM-DD` calendar window. Dec-Jan windows are grouped by winter season automatically.

### 5. Compare resorts for a trip

```sh
snow compare --json --from Madrid --days 7 --country ES,AD
snow compare --json --from Barcelona --start 2026-12-05 --end 2026-12-08 --sort drive --region Pyrenees
snow compare --json --from 43.3183,-1.9812 --sort price formigal candanchu baqueira
```

Combines official status, ensemble forecast, lift-pass price, and OSRM free-flow driving distance and duration. `--sort` accepts `snow` (default), `drive`, `open`, or `price`. The `LIVE` column is `yes` (official report with opening status), `partial` (live numbers such as depth but no opening status), `no` (no official live feed), or `error` (the live fetch failed). Compare official state, depth and open km only where both rows report them.

### 6. Print this skill

```sh
snow skill
```

Prints the canonical skill Markdown even without a checkout. `--json` changes only how `snow skill` prints errors.

### 7. Update the binary

```sh
snow update --check
snow update
```

`--check` prints whether a newer release exists and changes nothing. `update` downloads the latest release archive for this OS and architecture, verifies its SHA-256 against the release `checksums.txt`, and replaces this binary. It refuses to run on a build with no release version (`dev` from `go build` or `go install`) unless `--force` is given, and it never installs anything whose checksum does not match. Both modes accept `--json`.

### Common flags

- `--country ES,AD,FR,IT`: comma-separated ISO country filter.
- `--region Pyrenees`: case-insensitive region substring filter.
- `--elevation base|mid|top|<meters>`: altitude sent to Open-Meteo (default `mid`).
- `--resorts <path>`: override the embedded `resorts.json` catalog (useful for testing or adding worldwide resorts).
- `--no-cache`: force fresh HTTP requests (default cache TTLs: 30m reports, 2-3h forecasts, 30d climatology, 90d OSRM).
- `--json`: structured output.

## How to interpret the output (mandatory rules)

1. **Respect all four official report states.**
   - `open`: station is operating; quote `reported_depth_base_cm`, `reported_depth_top_cm`, `open_km`, and `open_lifts` when non-null.
   - `closed`: station explicitly reports closed (it may still report measured snow depth, such as 10-20 cm pre-season), or its published season has not started yet (`note` names the opening date and any pre-season figures are omitted or stale).
   - `no_report`: either no plain-HTTP feed exists (`adapter: "none"`), the resort published an empty pre-season/off-season report, or its bulletin carries snow depths without opening data (such a report can still include `reported_depth_base_cm`, `reported_depth_top_cm` and `last_snow_date`; check `note`). A bulletin whose dated forecast no longer matches today is stale and reports `no_report` with a stale-bulletin note and no depths. Never present this as `0 cm` or closed.
   - `error`: the HTTP fetch failed (see `note`); tell the user the live check failed instead of treating it as closed or snowless.
   - Any omitted (`null`) numeric field means "not reported", never `0`.

2. **Never confuse model grid-cell snow depth with piste depth.**
   - `report.reported_depth_base_cm` and `reported_depth_top_cm` are real station measurements.
   - `forecast.ecmwf.model_cell_depth_median_cm` is the coarse Open-Meteo grid-cell snowpack. It ignores `--elevation` and is only an order of magnitude. Compare it only against `climatology.mean_cm` (same model bias), never report it as measured snow on the pistes.

3. **Report ensemble distributions, not single numbers.**
   - Always cite `ecmwf.median_cm`, `ecmwf.p10` (chance of >=10 cm), `ecmwf.p20` (chance of >=20 cm), and `ecmwf.max_cm`, together with `gfs.median_cm` when present.
   - Past 7 days, never quote a single deterministic snowfall number.

4. **Surface model disagreement and horizon limits explicitly.**
   - If `forecast.reliable` is `false`, report `forecast.reliability_note` clearly (for example, ECMWF and GFS disagree, or only one model family covers the window). Never average ECMWF and GFS when they disagree.
   - GFS ensemble data ends around day 10 and ECMWF around day 14. If `forecast.out_of_range` is `true`, report the cutoff shown in `reliability_note` and re-run with a shorter window if helpful.

5. **Watch for shared grid cells.**
   - Resorts with identical `grid_lat` and `grid_lon` (such as Astun and Candanchu, or Grand Tourmalet and Saint-Lary) sit in the same ~0.25 degree model cell. Mention that their forecast comes from the same grid cell (differing only by elevation lapse correction).

6. **Honor the climatology glacier flag.**
   - If `climatology.suspect` is `true` (mean > 300 cm, such as Chamonix), state that the ERA5 grid cell sits on a glacier and do not use `mean_cm` as a normal baseline.

7. **Qualify OSRM driving times and verify geocoded origins.**
   - Always label driving duration as free-flow (no traffic, no tolls, no winter chain delays).
   - Check the resolved `origin.name`, `origin.lat`, and `origin.lon` in `compare --json`; if a city name resolved to the wrong country, re-run with explicit `lat,lon`.

## Recommended workflows

- **"Where should I ski this weekend from <city>?"**
  Run `snow compare --json --from <city> --days 5 --country ES,AD` (or `--region Pyrenees`). Filter for `report.state == "open"` (or note planned openings if pre-season), highlight top reliable snowfall and measured depth, and list free-flow drive time and lift-pass price.
- **"Will there be snow for my trip 10 days from now?"**
  Run `snow forecast --json --from <start> --to <end> <resorts>` and `snow climatology --json --window <MM-DD..MM-DD> <resorts>`. Report the ECMWF probability distribution, whether GFS agrees, and how the forecast cell depth compares to the 2015-2025 ERA5 baseline.
- **"What is open right now?"**
  Run `snow status --json --country ES,AD` (or `--region Pyrenees`). Group results by `open`, `closed`, and `no_report`/`error`, showing measured depth, open km/lifts, and recent 7-day snowfall.
