# Repo artwork

The three committed images in `assets/` are the project's face:

| file | size | used for |
| --- | --- | --- |
| `assets/social-preview.png` | 1280×640 | GitHub **Settings → Social preview** (also the OG card anywhere the repo is shared) |
| `assets/hero.png` | 1440×420 | banner at the top of `README.md` |
| `assets/icon.png` | 1024×1024 | GitHub avatar, favicon, anywhere a square mark is needed |

Only the **background photograph** is AI-generated. Every word — wordmark, tagline,
the terminal panel, the footnote — is HTML/CSS rendered by headless Chromium, so the
text is pixel-crisp and the terminal shows *real* `snow status` output rather than a
model's idea of it.

## The layers

```
assets/art/{social,hero,icon}.png      AI background, the only generated pixels
assets/build/{social,hero,icon}.html   the layout: scrim, type, terminal panel
assets/build/render.mjs                inlines fonts + art, screenshots, downscales
assets/build/fonts/                    Inter + JetBrains Mono (fetched, gitignored)
```

`art/candidates/` is scratch space for extra seeds and is not committed.

## Regenerating

```sh
# 1. one-time: fonts (Inter 400-800, JetBrains Mono 400/700)
node assets/build/fetch-fonts.mjs

# 2. render all three (needs chromium + ffmpeg on PATH)
node assets/build/render.mjs
node assets/build/render.mjs social     # or just one: social | hero | icon
```

`DSF=2` (the default) renders at double size and lets `ffmpeg` downscale with lanczos,
which keeps small type sharp on retina screens. `CHROME=/path/to/chromium` overrides the
browser. Anything with `ffmpeg` and Chromium works; no npm dependencies.

## Style

**Flat vector illustration** — layered mountain silhouettes, a pale moon disc, a midnight-to-teal
gradient sky. Chosen over three alternatives that were rendered and compared with identical type:

a cinematic photograph (what shipped first, kept in git history at `07d3acb`), a retro screen-print
travel poster (needs a bespoke layout — its paper border and the scrim fight each other), and an
isometric data diorama (close second; the strongest concept, but busier behind a terminal panel).

Flat vector won on two things the others cannot match: it reads at every size, and it carries no
AI artefacts at all — no invented rock shapes, no melting ridgelines.

## How the artwork was made

Local, open weights, no hosted API — **Qwen-Image 2.1 turbo** (Q8_0 GGUF, 8 steps, cfg 1.0) on a
Radeon RX 6800 XT, driven through the `open-higgsfield` skill's `comfy.sh still`
(`skills/open-higgsfield/scripts/still.py`).

| target | size | source |
| --- | --- | --- |
| `art/social.png` | 1280×640 | native render, seed 41 |
| `art/hero.png` | 1440×420 | crop `1280:373:0:190` + 1.13× lanczos upscale |
| `art/icon.png` | 1024×1024 | crop `560:560:620:80` + 1.83× lanczos upscale |

Prompt (seed 41), shared tail omitted:

> Flat vector illustration, minimal geometric alpine landscape: layered mountain silhouettes in deep
> navy and steel blue, snow caps as clean white shapes, a large pale sun disc low on the horizon,
> soft gradient sky from midnight blue to dusty teal, a few thin snowfall streaks, flat colour fills
> with no texture, generous calm negative space in the left third, poster-like composition, crisp
> edges, no text, no lettering, no watermark, no people.

The "no text" instruction matters: image models still misspell wordmarks, which is the other reason
all type is drawn in HTML.

**Known gap:** `hero` and `icon` are crops of the 2:1 frame, not native renders. Native wide and
square frames would give better compositions — the GPU box crashed twice mid-session before they
were made. To do it properly, re-render at 1440×420 and 1024×1024 with the same prompt and drop the
results in at `assets/art/hero.png` / `assets/art/icon.png`; nothing else needs to change.

## If you only want to swap the artwork

Drop a new PNG at `assets/art/<target>.png` (same name) and run `node assets/build/render.mjs`.
The scrim keeps the left third of `social.png`/`hero.png` dark enough for text; on art with a bright
left side, raise the `.scrim` opacities in the matching HTML file. To compare styles without
touching the committed images, `--art` and `--out` override the background and destination:

```sh
node assets/build/render.mjs social --art=try.png --out=/tmp/try-card.png
```

## Uploading the social preview

GitHub has no API for this. Open **Settings → Social preview → Edit → Upload** and pick
`assets/social-preview.png`. Until then only the README banner and the icon are visible.
