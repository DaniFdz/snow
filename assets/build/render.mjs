#!/usr/bin/env node
/**
 * Renders the committed banner templates to PNG with headless Chromium.
 *
 *   node assets/build/render.mjs            # all three targets
 *   node assets/build/render.mjs social     # just one
 *
 * The AI artwork is only the background. Every word on top — wordmark, tagline,
 * the terminal panel with real `snow status` output — is HTML/CSS, so text is
 * pixel-crisp and factually true. Fonts and art are inlined as data URLs so the
 * page has no file:// subresource exceptions to fight.
 *
 * Env: CHROME (default: chromium), DSF (default: 2 — render big, downscale with ffmpeg).
 */
import { readFile, writeFile, mkdtemp, rm, mkdir } from "node:fs/promises";
import { existsSync } from "node:fs";
import { execFile } from "node:child_process";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const HERE = dirname(fileURLToPath(import.meta.url));
const REPO = resolve(HERE, "../..");
const CHROME = process.env.CHROME || "chromium";
const DSF = Number(process.env.DSF || 2);

const TARGETS = {
  social: { template: "social.html", out: "assets/social-preview.png", width: 1280, height: 640, art: "assets/art/social.png" },
  hero: { template: "hero.html", out: "assets/hero.png", width: 1440, height: 420, art: "assets/art/hero.png" },
  icon: { template: "icon.html", out: "assets/icon.png", width: 1024, height: 1024, art: "assets/art/icon.png" },
};

const FONT_FACES = [
  ["Inter", 400, "inter-400.woff2"],
  ["Inter", 500, "inter-500.woff2"],
  ["Inter", 600, "inter-600.woff2"],
  ["Inter", 700, "inter-700.woff2"],
  ["Inter", 800, "inter-800.woff2"],
  ["JetBrains Mono", 400, "jbmono-400.woff2"],
  ["JetBrains Mono", 700, "jbmono-700.woff2"],
];

const run = (cmd, args) =>
  new Promise((res, rej) => {
    execFile(cmd, args, { maxBuffer: 1 << 26 }, (err, stdout, stderr) =>
      err ? rej(new Error(`${cmd} failed: ${stderr || stdout || err.message}`)) : res({ stdout, stderr }),
    );
  });

async function fontCss() {
  const parts = [];
  for (const [family, weight, file] of FONT_FACES) {
    const p = join(HERE, "fonts", file);
    if (!existsSync(p)) {
      throw new Error(`missing ${p} — run: node assets/build/fetch-fonts.mjs`);
    }
    const b64 = (await readFile(p)).toString("base64");
    parts.push(
      `@font-face{font-family:"${family}";font-style:normal;font-weight:${weight};font-display:block;` +
        `src:url(data:font/woff2;base64,${b64}) format("woff2")}`,
    );
  }
  return parts.join("\n");
}

async function dataUrl(path) {
  const ext = path.split(".").pop().toLowerCase();
  const mime = ext === "png" ? "image/png" : ext === "jpg" || ext === "jpeg" ? "image/jpeg" : "image/webp";
  return `data:${mime};base64,${(await readFile(path)).toString("base64")}`;
}

async function renderOne(name, t, fonts) {
  const artPath = join(REPO, t.art);
  if (!existsSync(artPath)) throw new Error(`${name}: artwork missing at ${t.art}`);

  let html = await readFile(join(HERE, t.template), "utf8");
  html = html.replace("/*__FONTS__*/", fonts).replace(/__ART__/g, await dataUrl(artPath));

  const work = await mkdtemp(join(tmpdir(), `snow-${name}-`));
  const page = join(work, "page.html");
  const big = join(work, "big.png");
  const outPath = join(REPO, t.out);
  await writeFile(page, html);
  await mkdir(dirname(outPath), { recursive: true });

  try {
    await run(CHROME, [
      "--headless=new",
      "--no-sandbox",
      "--disable-gpu",
      "--hide-scrollbars",
      "--force-color-profile=srgb",
      "--font-render-hinting=none",
      `--force-device-scale-factor=${DSF}`,
      `--window-size=${t.width},${t.height}`,
      `--user-data-dir=${join(work, "profile")}`,
      "--virtual-time-budget=4000",
      `--screenshot=${big}`,
      `file://${page}`,
    ]);

    if (DSF === 1) {
      await run("cp", [big, outPath]);
    } else {
      await run("ffmpeg", [
        "-v", "error", "-y", "-i", big,
        "-vf", `scale=${t.width}:${t.height}:flags=lanczos`,
        "-compression_level", "9",
        outPath,
      ]);
    }
  } finally {
    await rm(work, { recursive: true, force: true });
  }
  console.log(`ok ${name} -> ${t.out} (${t.width}x${t.height})`);
}

const wanted = process.argv.slice(2).filter((a) => !a.startsWith("--"));
const flags = Object.fromEntries(
  process.argv.slice(2)
    .filter((a) => a.startsWith("--"))
    .map((a) => a.replace(/^--/, "").split("=")),
);

const names = wanted.length ? wanted : Object.keys(TARGETS);
for (const n of names) if (!TARGETS[n]) throw new Error(`unknown target ${n}; use ${Object.keys(TARGETS).join(", ")}`);

// --art / --out swap the background and destination, for comparing style candidates
// without touching the committed images: node render.mjs social --art=x.png --out=y.png
for (const n of names) {
  if (flags.art) TARGETS[n].art = flags.art;
  if (flags.out) TARGETS[n].out = flags.out;
}

const fonts = await fontCss();
for (const n of names) await renderOne(n, TARGETS[n], fonts);
