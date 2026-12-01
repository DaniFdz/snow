# AGENTS.md

Guide for coding agents working in the `snow` repository.

## Layout

Flat `package main` Go CLI with zero external dependencies (Go standard library only). `resorts.json` is embedded into the binary via `//go:embed resorts.json` and can be overridden at runtime with `--resorts <path>`.

| File | Responsibility |
| --- | --- |
| `main.go` | CLI subcommand dispatch (`status`, `forecast`, `climatology`/`clim`, `compare`, `list`), flag parsing, table and JSON rendering |
| `resorts.go` | `Resort` catalog loader, filtering, elevation resolution, origin geocoding (`builtinPlaces` + Open-Meteo geocoding) |
| `resorts.json` | Resort metadata (coordinates, base/mid/top altitudes, piste km, pass price, timezone, official report adapter config) |
| `httpcache.go` | Shared HTTP client with Chrome User-Agent, per-host pacing, error reason extraction, and atomic SHA-256 disk cache |
| `openmeteo.go` | Open-Meteo ensemble (`ecmwf_ifs025`, `gfs025`), deterministic (`best_match`), recent 7-day snowfall, and ERA5 archive climatology |
| `osrm.go` | OSRM free-flow driving distance and duration client |
| `reports.go` | Normalized `OfficialReport` and plain-HTTP adapters (`npy`, `pirineu365`, `baqueira`, `candanchu`, `astun`, `sierranevada`, `aramon`, `grandvalira`, `livigno`, `bormio`) |
| `openmeteo_test.go` | Unit tests for ensemble statistics, null-member rejection, disagreement detection, horizon rules, climatology bucketing, glacier guard |
| `reports_test.go` | Fixture tests for official report adapters and state normalization |
| `SKILL.md` | Agent usage skill explaining how to run `snow` and interpret its output |

## Hard constraints

1. **No browser in the CLI.** Every data source in Go code must be a plain HTTP request. Use a browser only during development to inspect network XHR calls and discover JSON endpoints, then hardcode those endpoints.
2. **Keep zero third-party dependencies** in `go.mod` unless a task genuinely cannot be solved cleanly with the Go standard library.
3. **Respect free upstream endpoints.** Keep per-host request spacing in `httpcache.go` (350 ms default, 1050 ms for `router.project-osrm.org`) and keep disk caching enabled by default. Cache writes must stay atomic (write temp file, then rename).
4. **Update `SKILL.md` and `README.md`** whenever you add or change a command, flag, adapter, or JSON field.

## Data invariants (do not break)

1. **Always pass `elevation` to Open-Meteo.** `FetchEnsembleModel`, `FetchDeterministicWindow`, `FetchRecentSnowfall`, and `FetchClimatology` reject `altM <= 0`. Omitting `elevation` evaluates precipitation at the valley grid cell and turns mountain snow into rain.
2. **Never label Open-Meteo `snow_depth` as piste depth.** Open-Meteo `snow_depth` ignores the `elevation` parameter and reflects the coarse grid cell only. Keep it named `CellDepthMedianCM` / `CELL DEPTH*` with the footnote.
3. **Suppress deterministic snowfall past 7 days.** `resolveForecastWindow` returns `includeDet = true` only when the window ends within 7 days (today through today+6). Past 7 days, show ensemble distributions only (median, P>=10, P>=20, max).
4. **Reject incomplete or all-null ensemble windows.** Do not sum `nil` hours as `0.0 cm`. `parseEnsembleResponse` requires every hour in the requested window to be non-null per member and checks full date-range coverage. GFS ensemble stops around day 10 and ECMWF around day 14; missing coverage must report the cutoff date or `SINGLE MODEL FAMILY ONLY`, never `0.0 cm`.
5. **Do not average disagreeing model families.** `CheckModelAgreement` must flag `reliable: false` when ECMWF and GFS diverge sharply rather than averaging them.
6. **Preserve four distinct official report states and null fields.** States are `open`, `closed`, `no_report`, and `error` (HTTP/transport failure). Numeric fields on `OfficialReport` are pointers (`*int`, `*float64`); empty upstream strings or hidden fields stay `nil`, never coerced to `0`.
7. **Climatology bucketing and glacier guard.** For Dec-Jan wrap windows (`startMMDD > endMMDD`), group by winter season (December of year Y with January of year Y+1) and drop partial boundary seasons. Clamp archive `end_date` to today so asking for the current year does not HTTP 400. Flag means above 300 cm as `suspect` (ERA5 glacier cells such as Chamonix).

## Known upstream quirks in `reports.go`

- **N'Py (`api.n-py.com/resorts/{id}`):** Requires header `accept-version: 2`. `lifts.overall` can be `null` (Peyragudes). `alpineSkiTrails.list[].lengthInMeters` can be `null` (Cauterets has none, Tourmalet is partial); only emit `TotalKM` when every trail has a length so catalog `piste_km` stays intact. Break `lastSnowFall.date` ties by taking the maximum depth across sectors.
- **Pirineu365 (`api.pirineu365.cat`):** Check `is_winter` (false in summer means `no_report`), treat empty `open_status` as `no_report` even when `is_active` is true, and gate numeric fields strictly on each block's `display` boolean.
- **Baqueira-Beret:** Requires a browser-like `User-Agent` (returns HTTP 403 otherwise). Guard empty `{}` summary payloads as `no_report`.
- **Astun (`candanchu.com/api/parte`):** `tipo.id == "2"` is a pre-opening forecast, not live open slopes. Report `closed` with a note when `tipo.id == "2"`.
- **Candanchu (`candanchu.com/data/estado.json`):** Use `estado.json` for real live open/closed state instead of `api/parte`.
- **Sierra Nevada (`umb.sierranevada.es`):** Require `Name == "Hoy"` (do not fall back to `Prevision`). Guard the `espesorminimo == "9999"` sentinel for missing depth, and parse both `m` and `km` units in `@kilometrosesquiables`.
- **Aramon:** Keep the first match per stat label and let an explicit `Estacion cerrada` banner take precedence over stray km numbers.
- **Grandvalira / Ordino / Pal:** Strip `<svg>` blocks, match `<progress id="slopes-progress">` and `<progress id="facilities-progress">` explicitly, and do not mark ski status `open` from `facilities` alone (summer gondolas run with 0 open ski slopes).
- **Bormio:** Limit snowfall table parsing to the first `</table>` (current season); archive seasons appear in later tables.
- **Font-Romeu, Ax 3 Domaines, Les Angles:** Set to `adapter: "none"` because Font-Romeu and Ax push live status over Digisnow MQTT and Les Angles' Lumiplan bulletin returns HTTP 500.

## Adding a resort or report adapter

1. Add the resort entry to `resorts.json` with accurate coordinates, `alt_base`, `alt_mid` (typically 1900-2400 m for Pyrenees/Alps), `alt_top`, `piste_km`, `pass_eur`, `timezone`, and `report`. Add `drive_lat`/`drive_lon` if road parking differs from the mountain point.
2. For a new aggregator, inspect its network XHR traffic in a browser during development to locate a plain-HTTP JSON or server-rendered endpoint.
3. Implement `fetch<Name>` and a pure `parse<Name>` function in `reports.go`, wire it in `FetchOfficialReport`, and add fixture tests in `reports_test.go` covering open, closed, pre-season empty, and malformed payloads.
4. Run a live smoke test with `./snow status --no-cache <resort-id>`.

## Build and verification

```sh
gofmt -w .
go vet ./...
go test -race -count=1 ./...
go build -o snow .
```

Run a quick live check against real endpoints after changing any parser or Open-Meteo logic:

```sh
./snow status --no-cache formigal baqueira luz-ardiden
./snow forecast --no-cache --days 10 formigal baqueira
./snow climatology --no-cache --window 12-01..12-10 formigal chamonix
```
