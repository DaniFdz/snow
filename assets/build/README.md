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

## How the artwork was made

Local, open weights, no hosted API — **Qwen-Image 2.1 turbo** (Q8_0 GGUF, 8 steps, cfg 1.0)
on a Radeon RX 6800 XT, driven through the `open-higgsfield` skill's `comfy.sh still`
(`skills/open-higgsfield/scripts/still.py`).

| target | size | seed | prompt emphasis |
| --- | --- | --- | --- |
| social | 1280×640 | 11 | Pyrenean ski ridge at sunrise, spindrift, deep navy sky, stars |
| hero | 1536×448 | 21 | panoramic range, golden plume in the right third, hazy valley layers |
| icon | 1024×1024 | 31 | one centered snow-capped peak, first light, snow plume off the summit |

Shared prompt tail: *cinematic photograph, extremely detailed, medium format film, subtle
grain, cold blue shadows and warm amber highlights, no text, no watermark, no people.*
The "no text" instruction matters: image models still misspell wordmarks, which is the other
reason all type is drawn in HTML.

## If you only want to swap the photograph

Drop a new PNG at `assets/art/<target>.png` (same name) and run `node assets/build/render.mjs`.
The scrim keeps the left third of `social.png`/`hero.png` dark enough for text; on a photo
with a bright left side, raise the `.scrim` opacities in the matching HTML file.

## Uploading the social preview

GitHub has no API for this. Open **Settings → Social preview → Edit → Upload** and pick
`assets/social-preview.png`. Until then only the README banner and the icon are visible.
