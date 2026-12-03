# AGENTS.md

Guide for coding agents working in the `snow` repository.

## Layout

Standard Go CLI layout (`cmd/snow` + `internal/...`) with zero external dependencies (Go standard library only). `internal/resorts/resorts.json` is embedded into the binary via `//go:embed resorts.json` and can be overridden at runtime with `--resorts <path>`.

| Path | Responsibility |
| --- | --- |
| `cmd/snow/cli.go` | Subcommand dispatch, flag parsing, help and command-level errors |
| `cmd/snow/main.go` | CLI entry point, resort queries, and table and JSON results |
| `cmd/snow/update.go` | Self-update from GitHub releases: version compare, asset select, sha256 verify, atomic replace |
| `cmd/snow/*_test.go` | CLI behavior and forecast window tests |
| `internal/httpcache/client.go` | Shared HTTP client with Chrome User-Agent, per-host pacing, error reason extraction, and atomic SHA-256 disk cache |
| `internal/resorts/resorts.go` | `Resort` catalog loader, filtering, elevation resolution, origin geocoding (`builtinPlaces` + Open-Meteo geocoding) |
| `internal/resorts/resorts.json` | Embedded resort metadata (coordinates, base/mid/top altitudes, piste km, pass price, timezone, official report adapter config) |
| `internal/openmeteo/openmeteo.go` | Open-Meteo ensemble (`ecmwf_ifs025`, `gfs025`), deterministic (`best_match`), recent 7-day snowfall, and ERA5 archive climatology |
| `internal/openmeteo/openmeteo_test.go` | Unit tests for ensemble statistics, null-member rejection, disagreement detection, climatology bucketing, glacier guard |
| `internal/osrm/osrm.go` | OSRM free-flow driving distance and duration client |
| `internal/reports/reports.go` | Normalized `Report` type, `Fetch` dispatch, shared parsing helpers |
| `internal/reports/spain.go` | Spanish resort adapters (`pirineu365`, `baqueira`, `candanchu`, `astun`, `sierranevada`, `aramon`) |
| `internal/reports/andorra.go` | Andorra adapter (`grandvalira`, Ordino Arcalis, Pal Arinsal) |
| `internal/reports/france.go` | French Pyrenees adapter (`npy`) |
| `internal/reports/italy.go` | Italian Alps adapters (`livigno`, `bormio`) |
| `internal/reports/lumiplan.go` | Lumiplan bulletin adapter (`lumiplan`: Tignes, Chamonix, Les Angles) |
| `internal/reports/altiservice.go` | Altiservice snow page adapter (`altiservice`: Font-Romeu, Saint-Lary) |
| `internal/reports/aten.go` | ATEN live-domain page adapter (`aten`: Alpe d'Huez) |
| `internal/reports/reports_test.go` | Fixture tests for official report adapters and state normalization |
| `scripts/install.sh` | POSIX installer fetching the latest GitHub Release tarball + `checksums.txt` into `~/.local/bin` (`SNOW_INSTALL_DIR`) |
| `.github/workflows/release.yml` | Builds `linux`/`darwin` `amd64`/`arm64` tarballs + `checksums.txt` and publishes a GitHub Release on `v*` tags |
| `skills/snow/SKILL.md` | Canonical agent skill explaining how to run `snow` and interpret its output |
| `assets/` | Committed repo artwork: README banner, GitHub social preview, square icon (`assets/build/README.md` explains regeneration) |
| `skills/snow/skill.go` | Embeds the canonical Markdown for `snow skill` |

## Hard constraints

1. **Every change to `main` lands through a pull request.** Never commit or push to `main`, not even a one-line docs fix. Work on a branch named `dani.fernandez/<slug>`, push it, and open a PR:

   ```sh
   git switch -c dani.fernandez/<slug>
   git commit -m '<message>'
   git push -u origin HEAD && gh pr create --fill
   ```

   `main` has branch protection that requires a PR and the `test` check and blocks force pushes and deletions, admins included. Run `sh scripts/install-hooks.sh` once per checkout so the tracked `.githooks/pre-push` fails before the network with the same message.
2. **An agent merges only after the operator confirms that PR.** Open the PR, report it, and stop. The confirmation is the `merge-approved` label on that PR: merge once it is there, and never add it yourself, because putting it on under the operator's name is the exact mistake it exists to prevent. Never enable auto-merge, never mark a draft ready, and never push a tag. A confirmation covers the PR it is on and expires with it: "create a PR and merge" for one change does not authorize the next one, and nothing is confirmed until the label is on the PR.
3. **No browser in the CLI.** Every data source in Go code must be a plain HTTP request. Use a browser only during development to inspect network XHR calls and discover JSON endpoints, then hardcode those endpoints.
4. **Keep zero third-party dependencies** in `go.mod` unless a task genuinely cannot be solved cleanly with the Go standard library.
5. **Respect free upstream endpoints.** Keep per-host request spacing in `internal/httpcache/client.go` (350 ms default, 1050 ms for `router.project-osrm.org`) and keep disk caching enabled by default. Cache writes must stay atomic (write temp file, then rename).
6. **Always update `skills/snow/SKILL.md` (and `README.md`) in the same change** whenever you update anything in the CLI: commands, flags, defaults, output or JSON fields, resort catalog behavior, report adapters, or data interpretation rules. `snow skill` prints this file from the binary. Do not maintain a second copy.

## Data invariants (do not break)

1. **Always pass `elevation` to Open-Meteo.** `FetchEnsembleModel`, `FetchDeterministicWindow`, `FetchRecentSnowfall`, and `FetchClimatology` reject `altM <= 0`. Omitting `elevation` evaluates precipitation at the valley grid cell and turns mountain snow into rain.
2. **Never label Open-Meteo `snow_depth` as piste depth.** Open-Meteo `snow_depth` ignores the `elevation` parameter and reflects the coarse grid cell only. Keep it named `CellDepthMedianCM` / `CELL DEPTH*` with the footnote.
3. **Suppress deterministic snowfall past 7 days.** `resolveForecastWindow` returns `includeDet = true` only when the window ends within 7 days (today through today+6). Past 7 days, show ensemble distributions only (median, P>=10, P>=20, max).
4. **Reject incomplete or all-null ensemble windows.** Do not sum `nil` hours as `0.0 cm`. `parseEnsembleResponse` requires every hour in the requested window to be non-null per member and checks full date-range coverage. GFS ensemble stops around day 10 and ECMWF around day 14; missing coverage must report the cutoff date or `SINGLE MODEL FAMILY ONLY`, never `0.0 cm`.
5. **Do not average disagreeing model families.** `CheckModelAgreement` must flag `reliable: false` when ECMWF and GFS diverge sharply rather than averaging them.
6. **Preserve four distinct official report states and null fields.** States are `open`, `closed`, `no_report`, and `error` (HTTP/transport failure). Numeric fields on `reports.Report` are pointers (`*int`, `*float64`); empty upstream strings or hidden fields stay `nil`, never coerced to `0`.
7. **Climatology bucketing and glacier guard.** For Dec-Jan wrap windows (`startMMDD > endMMDD`), group by winter season (December of year Y with January of year Y+1) and drop partial boundary seasons. Clamp archive `end_date` to today so asking for the current year does not HTTP 400. Flag means above 300 cm as `suspect` (ERA5 glacier cells such as Chamonix).
8. **A depth-only bulletin stays `no_report`.** When a feed publishes snow depths but no opening data (Les Angles pre-season), keep the measured depth fields and `no_report` with a note. Never infer `closed` or `0 cm` from missing opening data.

## Known upstream quirks in `internal/reports/`

- **N'Py (`api.n-py.com/resorts/{id}`):** Requires header `accept-version: 2`. `lifts.overall` can be `null` (Peyragudes). `alpineSkiTrails.list[].lengthInMeters` can be `null` (Cauterets has none, Tourmalet is partial); only emit `TotalKM` when every trail has a length so catalog `piste_km` stays intact. Break `lastSnowFall.date` ties by taking the maximum depth across sectors.
- **Pirineu365 (`api.pirineu365.cat`):** Check `is_winter` (false in summer means `no_report`), treat empty `open_status` as `no_report` even when `is_active` is true, and gate numeric fields strictly on each block's `display` boolean.
- **Baqueira-Beret:** Requires a browser-like `User-Agent` (returns HTTP 403 otherwise). Guard empty `{}` summary payloads as `no_report`.
- **Astun (`candanchu.com/api/parte`):** `tipo.id == "2"` is a pre-opening forecast, not live open slopes. Report `closed` with a note when `tipo.id == "2"`.
- **Candanchu (`candanchu.com/data/estado.json`):** Use `estado.json` for real live open/closed state instead of `api/parte`.
- **Sierra Nevada (`umb.sierranevada.es`):** Require `Name == "Hoy"` (do not fall back to `Prevision`). Guard the `espesorminimo == "9999"` sentinel for missing depth, and parse both `m` and `km` units in `@kilometrosesquiables`.
- **Aramon:** Keep the first match per stat label and let an explicit `Estacion cerrada` banner take precedence over stray km numbers.
- **Grandvalira / Ordino / Pal:** Strip `<svg>` blocks, match `<progress id="slopes-progress">` and `<progress id="facilities-progress">` explicitly, and do not mark ski status `open` from `facilities` alone (summer gondolas run with 0 open ski slopes).
- **Bormio:** Limit snowfall table parsing to the first `</table>` (current season); archive seasons appear in later tables.
- **Lumiplan (`bulletinv3.lumiplan.pro/bulletin.php?station={slug}&region={alpes|pyrenees}`):** The v3 host works where `bulletin.lumiplan.pro` returns HTTP 500 (Les Angles). Unknown station slugs return a ~636-byte empty page, so a configured URL that suddenly stops parsing means the slug moved. Depths are per snow zone: base is the lowest-altitude zone and top the highest, never the smallest and largest number. Use the published `totaux_row` counts when present (Tignes ships 19/19 lifts and 39/41 pistes there); otherwise count POIs with a known status icon inside `div class="picto"`, skipping `out_period` items, and skip the rest of the page so the status legend cannot leak in. The "Mis à jour" line is page generation time and changes on every request, so never expose it as `updated_at`. Les Angles publishes depths with no lift or piste cards, so it stays `no_report` with the depth fields and the "snow depths only" note. When such a depth-only bulletin dates its forecast ("Pour aujourd'hui lundi 06"), compare that weekday and day with today: a mismatch means the page is stale, so drop the depths and report a stale-bulletin note instead.
- **Altiservice (`altiservice.com/{resort}/meteo-et-enneigement`):** The snow depth, last snowfall and open piste/lift counts are server-rendered on the `meteo-et-enneigement` page. Only `/info-pistes` carries the update timestamp; do not fetch both pages just for it. The page also publishes each station's season dates, and the snow block can still hold last season's closing figures days before opening (Font-Romeu showed 41/41 and 150-220 cm on 3 December with a 4 December opening). Gate on the station's own season dates from the breadcrumb and the "Ouverture prévisionnelle" block: outside the season, an all-open report is stale and must become `closed` with the season note. Require an open piste for `open`, so a summer sightseeing lift alone does not mark the ski area open.
- **ATEN (`live.aten-altitude.com/{slug}/`):** Server-rendered HTML with one "Hauteur de neige" block per altitude-tagged `zoneTitle`: base is the lowest zone and top the highest, not the smallest and largest number (Vaujany 1250 m can report more than Oz 1350 m). A summary `<b>open</b> / total` block follows per lifts and pistes; a `0 / 0` summary is a real off-season answer, not a parse failure. The "Mise à jour" line is page generation time and changes every second, so never expose it as `updated_at`. Only `alpehuez` is known on this host; other slugs return HTTP 404.
- **Ax 3 Domaines:** Stays `adapter: "none"`: `ax-ski.com` answers HTTP 403 over plain HTTP and fails TLS certificate validation, so there is no usable plain-HTTP feed. Re-check with a browser before writing a parser.

## Adding a resort or report adapter

1. Add the resort entry to `internal/resorts/resorts.json` with accurate coordinates, `alt_base`, `alt_mid` (typically 1900-2400 m for Pyrenees/Alps), `alt_top`, `piste_km`, `pass_eur`, `timezone`, and `report`. Add `drive_lat`/`drive_lon` if road parking differs from the mountain point.
2. For a new aggregator, inspect its network XHR traffic in a browser during development to locate a plain-HTTP JSON or server-rendered endpoint. Check for a Lumiplan bulletin (`bulletinv3.lumiplan.pro`), an Altiservice `meteo-et-enneigement` page, or an ATEN `live.aten-altitude.com` page before writing a parser from scratch.
3. Implement `fetch<Name>` and a pure `parse<Name>` function in the matching country file under `internal/reports/` (or its own file for a cross-country provider such as Lumiplan), wire it in `reports.Fetch` (`internal/reports/reports.go`), and add fixture tests in `internal/reports/reports_test.go` covering open, closed, pre-season empty, and malformed payloads.
4. Run a live smoke test with `./snow status --no-cache <resort-id>`.

## Build and verification

```sh
gofmt -w .
go vet ./...
go test -race -count=1 ./...
for f in scripts/install.sh scripts/install-hooks.sh scripts/check-pr-merge.sh .githooks/pre-push; do sh -n "$f" || exit 1; done
go build -o snow ./cmd/snow
```

On pushes to `main` and pull requests, CI runs vet, race tests, and those four syntax checks without contacting data providers. On a push to `main` it also runs `pr-only`, which calls `sh scripts/check-pr-merge.sh "$GITHUB_SHA"` and fails when that commit has no merged pull request. The script is the CI tripwire and an audit for `main`; it cannot answer for a commit that is still only local, so do not expect it to pass before a branch is pushed and its PR merged.

The live smoke test skips unless `SNOW_E2E=1`. It checks ECMWF and GFS forecasts, ERA5 seasons, modeled temperatures at two elevations, and N'Py and Pirineu365 reports. It disables the disk cache but keeps request pacing. Use `-count=1` to prevent Go from replaying a cached test result:

```sh
SNOW_E2E=1 go test -count=1 -v ./...
```

To publish a release binary for `scripts/install.sh`, tag the commit on `main` and push the tag (`git tag v0.1.0 && git push origin v0.1.0`). Pushing a tag is not a push to `main`, so branch protection does not block it.

Run a quick live check against real endpoints after changing any parser or Open-Meteo logic:

```sh
./snow status --no-cache formigal baqueira luz-ardiden
./snow forecast --no-cache --days 10 formigal baqueira
./snow climatology --no-cache --window 12-01..12-10 formigal chamonix
```

## Rules and what enforces them

A rule an agent can break with nothing failing is not a rule. Each constraint above appears here with the check that catches it; `review only` means no automated check exists and you must not rely on one.

| Rule | Enforced by |
| --- | --- |
| Every change to `main` lands through a pull request | GitHub branch protection on `main` (PR required, `test` required, force pushes and deletions blocked, admins included); `.githooks/pre-push` fails locally after `sh scripts/install-hooks.sh`; `scripts/check-pr-merge.sh` reddens the `pr-only` job on `main` |
| Merge only after the operator adds `merge-approved` to that PR | The `merge-approval` CI job fails any PR without the label and `main` requires that check, admins included, so nothing merges without the confirmation on it. Nothing stops an agent from adding the label under the operator's account, so the half that matters is `review only`: never add it yourself |
| Always pass `elevation` to Open-Meteo | `FetchEnsembleModel`, `FetchDeterministicWindow`, `FetchRecentSnowfall`, and `FetchClimatology` reject `altM <= 0`, and `internal/openmeteo/openmeteo_test.go` covers it |
| Never label model `snow_depth` as piste depth | `review only`: keep the `CellDepthMedianCM` / `CELL DEPTH*` names |
| Suppress deterministic snowfall past 7 days | `resolveForecastWindow` and the forecast-window tests in `cmd/snow` |
| Reject incomplete or all-null ensemble windows | `parseEnsembleResponse` rejects them; ensemble tests cover missing coverage |
| Do not average disagreeing model families | `CheckModelAgreement` returns `reliable: false`; ensemble tests cover divergence |
| Keep the four report states and null fields | `reports.Report` uses `*int` / `*float64`; fixture tests in `internal/reports/reports_test.go` |
| Keep zero third-party dependencies | `review only` |
| Keep per-host pacing and the disk cache, atomic writes | `review only`; `internal/httpcache` is the only HTTP entry point |
| Update `skills/snow/SKILL.md` and `README.md` with CLI changes | `review only` |
