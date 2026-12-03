![snow — ski-station snow reports, ensemble snowfall probabilities, ERA5 baselines and drive times from the terminal](assets/hero.png)

# snow

`snow` is a Go CLI that reports ski-station snow status, recent snowfall, multi-member snowfall probability distributions, ERA5 snow-depth climatology, and driving-time comparisons. Every request uses plain HTTP with no browser and no API keys.

## Install

Linux or macOS (installs the latest release binary into `~/.local/bin`, override with `SNOW_INSTALL_DIR`):

```sh
curl -fsSL https://raw.githubusercontent.com/DaniFdz/snow-cli/main/scripts/install.sh | sh
snow --version
```

Or with Go:

```sh
go install github.com/DaniFdz/snow-cli/cmd/snow@latest
```

Or build locally:

```sh
go build -o snow ./cmd/snow
```

## Update

```sh
snow update            # install the latest release over this binary
snow update --check    # only report: up to date, or which release is newer
snow update --force    # reinstall the current release (or replace a local build)
```

`update` reads the latest GitHub release, downloads `snow_<version>_<os>_<arch>.tar.gz`, verifies its SHA-256 against that release's `checksums.txt`, and replaces the running binary atomically. A checksum mismatch installs nothing.

It refuses to touch a binary that was not built from a release (`go build` and `go install` leave the version at `dev`) unless you pass `--force`, because that build is yours and overwriting it loses it; `--check` still reports the latest release in that case. The new binary is written next to the old one, so an install under `/usr/local/bin` needs the permissions to match.

## Agent skill

The canonical agent skill is `skills/snow/SKILL.md`. It is embedded in the binary and printed by `snow skill`, so the Markdown works offline and in any directory.

Install it for an agent with the skills CLI:

```sh
npx skills add DaniFdz/snow-cli --skill snow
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

# Print the embedded agent skill
./snow skill

# Update the binary from the latest release
./snow update --check
```

## Flags

Data commands accept `--json`, `--elevation base|mid|top|<meters>` (default `mid`), `--resorts <path>`, `--country`, `--region`, and `--no-cache`. `snow skill` always prints Markdown and accepts `--json` for errors only.

| Command | Flags beyond the common set |
| --- | --- |
| `status` | `--no-recent` |
| `forecast` | `--days` (default 7, max 16), `--from`, `--to` |
| `climatology` / `clim` | `--window` (default: next 10 days), `--years` (default `2015..2025`) |
| `compare` | `--from` (required city or `lat,lon`), `--days` (default 7), `--start`, `--end`, `--sort snow\|drive\|open\|price` (default `snow`) |
| `list` | none |

Flags can go before the command name or among the resort names, so `snow --json status baqueira` and `snow status baqueira --json` both work. A flag that takes a value consumes exactly one following argument unless you use `=`, even when that argument looks like a command or another flag. Write boolean flags as `--json`, `--json=true`, or `--json=false`, not `--json false`. The last setting wins. A standalone `--` ends flag parsing.

`snow --help` lists the commands, and each command has its own `--help` with its usage, applicable flags, defaults, and a runnable example. Help is a successful text response even when `--json` is set. When a command fails in JSON mode, `snow` writes one `{"error":"..."}` object to stdout and exits 1; without JSON mode the error goes to stderr.

## Data sources and safeguards

- **Ensemble forecasts.** `ensemble-api.open-meteo.com/v1/ensemble` (`ecmwf_ifs025`, 51 members; `gfs025`, 31 members; 16-day cap). Always passes an explicit elevation so precipitation is lapse-corrected instead of evaluated at the valley grid cell. Reports median, P(>=10 cm), P(>=20 cm), and wettest member. Marks strong ECMWF/GFS divergence as unreliable instead of averaging them.
- **Deterministic forecasts.** `api.open-meteo.com/v1/forecast` (`best_match`) for 7-day past snowfall and short-horizon (<=7 day) snowfall. Suppressed past 7 days where a single deterministic run misleads.
- **Model snow depth warning.** Open-Meteo `snow_depth` ignores the `elevation` parameter and reflects the coarse grid cell. `snow` labels it as grid-cell depth, never piste depth.
- **Climatology.** `archive-api.open-meteo.com/v1/archive` (`snow_depth_mean`, 2015-2025) in one request per resort. Flags means above 300 cm as suspect ERA5 glacier cells.
- **Driving routes.** `router.project-osrm.org/route/v1/driving` (rate-limited to ~1 req/s). Always labeled as free-flow time with no traffic or tolls.
- **Official snow reports.** Plain-HTTP adapters normalized to four states (`open`, `closed`, `no_report`, `error`) with missing values left null instead of coerced to zero: N'Py (`api.n-py.com`), Pirineu365 (`api.pirineu365.cat`), Baqueira-Beret (`baqueira.es/bb-content/headless`), Candanchu (`candanchu.com/data/estado.json`), Astun (`candanchu.com/api/parte`), Sierra Nevada (`umb.sierranevada.es`), Aramon, Grandvalira/Ordino/Pal, Livigno, Bormio, Lumiplan bulletins (`bulletinv3.lumiplan.pro`) for Tignes, Chamonix and Les Angles, Altiservice (`altiservice.com`) for Font-Romeu and Saint-Lary, and ATEN (`live.aten-altitude.com`) for Alpe d'Huez. `compare` marks each row `LIVE=yes|partial|no|error` so missing or failed official data is not ranked as if it were measured.
- **Disk cache.** Responses cache under the OS user cache directory (`snow/`) with per-source TTLs (30 minutes for live reports, 2-3 hours for forecasts, 30 days for archive climatology, 90 days for OSRM routes).
