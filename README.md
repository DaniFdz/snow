# snow

`snow` is a Go CLI that reports ski-station snow status, recent snowfall, multi-member snowfall probability distributions, ERA5 snow-depth climatology, and driving-time comparisons. Every request uses plain HTTP with no browser and no API keys.

## Install

Linux or macOS (installs the latest release binary into `~/.local/bin`, override with `SNOW_INSTALL_DIR`):

```sh
curl -fsSL https://raw.githubusercontent.com/DaniFdz/snow/main/scripts/install.sh | sh
snow --version
```

Or with Go:

```sh
go install github.com/DaniFdz/snow/cmd/snow@latest
```

Or build locally:

```sh
go build -o snow ./cmd/snow
```

## Commands

```sh
# Official live status and recent 7-day snowfall at mid-mountain
./snow status --country ES,AD
./snow status baqueira formigal luz-ardiden

# Probabilistic snowfall forecast (ECMWF 51 members + GFS 31 members, up to 16 days)
./snow forecast --days 10 baqueira formigal grandvalira
./snow forecast --from 2026-12-05 --to 2026-12-08 --region Pyrenees

# ERA5 multi-year snow-depth baseline for a calendar window
./snow climatology --window 12-01..12-10 formigal baqueira chamonix

# Compare status, forecast, lift-pass price, and OSRM free-flow drive time
./snow compare --from Madrid --days 7 --country ES,AD
./snow compare --from 41.3874,2.1686 --sort drive baqueira grandvalira

# List configured resorts
./snow list
```

Every command supports `--json`, `--elevation base|mid|top|<meters>`, `--resorts <path>`, `--country`, `--region`, and `--no-cache`.

## Data sources and safeguards

- **Ensemble forecasts.** `ensemble-api.open-meteo.com/v1/ensemble` (`ecmwf_ifs025`, 51 members; `gfs025`, 31 members; 16-day cap). Always passes an explicit elevation so precipitation is lapse-corrected instead of evaluated at the valley grid cell. Reports median, P(>=10 cm), P(>=20 cm), and wettest member. Marks strong ECMWF/GFS divergence as unreliable instead of averaging them.
- **Deterministic forecasts.** `api.open-meteo.com/v1/forecast` (`best_match`) for 7-day past snowfall and short-horizon (<=7 day) snowfall. Suppressed past 7 days where a single deterministic run misleads.
- **Model snow depth warning.** Open-Meteo `snow_depth` ignores the `elevation` parameter and reflects the coarse grid cell. `snow` labels it as grid-cell depth, never piste depth.
- **Climatology.** `archive-api.open-meteo.com/v1/archive` (`snow_depth_mean`, 2015-2025) in one request per resort. Flags means above 300 cm as suspect ERA5 glacier cells.
- **Driving routes.** `router.project-osrm.org/route/v1/driving` (rate-limited to ~1 req/s). Always labeled as free-flow time with no traffic or tolls.
- **Official snow reports.** Plain-HTTP adapters normalized to three states (`open`, `closed`, `no_report`) with missing values left null instead of coerced to zero: N'Py (`api.n-py.com`), Pirineu365 (`api.pirineu365.cat`), Baqueira-Beret (`baqueira.es/bb-content/headless`), Candanchu (`candanchu.com/data/estado.json`), Astun (`candanchu.com/api/parte`), Sierra Nevada (`umb.sierranevada.es`), Aramon, Grandvalira/Ordino/Pal, Livigno, and Bormio.
- **Disk cache.** Responses cache under the OS user cache directory (`snow/`) with per-source TTLs (30 minutes for live reports, 2-3 hours for forecasts, 30 days for archive climatology, 90 days for OSRM routes).
