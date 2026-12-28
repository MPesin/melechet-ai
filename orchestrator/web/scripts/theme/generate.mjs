// Generates every theme artefact from theme/theme.json and theme/mark.json, so the
// look of the app has one source of truth. Run by the Vite plugin (./vite-plugin.mjs)
// on every dev start and build; `npm run gen:theme` runs it by hand.
//
// Outputs (all git-ignored, never edit them):
//   src/styles/tokens.css        CSS custom properties, light and dark, and @font-face rules
//   public/favicon.svg           the mark
//   public/icons/*.png           PWA icons
//   public/manifest.webmanifest  PWA manifest (name and description from the default locale)
import { mkdirSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { renderIcon } from "./icons.mjs";

export const webRoot = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
export const themeDir = join(webRoot, "theme");
const DEFAULT_LOCALE_COMMON = join(webRoot, "src", "i18n", "locales", "en", "common.json");

const readJson = (path) => JSON.parse(readFileSync(path, "utf8"));

export function loadTheme() {
  return {
    theme: readJson(join(themeDir, "theme.json")),
    mark: readJson(join(themeDir, "mark.json")),
    app: readJson(DEFAULT_LOCALE_COMMON).app,
  };
}

// A colour named in theme.json's brand or browser sections, resolved against a scheme.
function color(theme, name, scheme = "light") {
  const value = theme.colors[scheme][name];
  if (!value) throw new Error(`theme.json: no ${scheme} colour named "${name}"`);
  return value;
}

const HEADER = "/* Generated from theme/theme.json by scripts/theme/generate.mjs. Do not edit. */\n";

export function tokensCss(theme) {
  const vars = (entries, indent) => entries.map(([k, v]) => `${indent}--${k}: ${v};`).join("\n");
  const fontVars = Object.entries(theme.fonts).map(([k, f]) => [
    k,
    f.family ? `"${f.family}", ${f.fallback}` : f.fallback,
  ]);
  const faces = Object.values(theme.fonts)
    .filter((f) => f.files)
    .flatMap((f) =>
      Object.entries(f.files).map(
        ([subset, url]) => `@font-face {
  font-family: "${f.family}";
  font-style: normal;
  font-weight: ${f.weight};
  font-display: swap;
  src: url("${url}") format("woff2");
  unicode-range: ${theme.unicodeRanges[subset]};
}`,
      ),
    );
  const dark = (indent) =>
    vars(Object.entries(theme.colors.dark), indent) +
    `\n${indent}--theme-color: ${color(theme, theme.browser.themeColor.dark, "dark")};`;
  return `${HEADER}
${faces.join("\n\n")}

:root {
  color-scheme: light dark;

${vars(Object.entries(theme.colors.light), "  ")}
  --theme-color: ${color(theme, theme.browser.themeColor.light, "light")};

${vars(Object.entries(theme.tokens), "  ")}
${vars(fontVars, "  ")}
}

/* The person's choice (public/color-scheme.js sets data-theme) wins over the device's. */
:root[data-theme="light"] {
  color-scheme: light;
}

:root[data-theme="dark"] {
  color-scheme: dark;
${dark("  ")}
}

@media (prefers-color-scheme: dark) {
  :root:not([data-theme="light"]) {
${dark("    ")}
  }
}
`;
}

function brandColors(theme) {
  return {
    tile: color(theme, theme.brand.tile),
    edge: color(theme, theme.brand.edge),
    glyph: color(theme, theme.brand.glyph),
  };
}

export function faviconSvg(theme, mark) {
  const c = brandColors(theme);
  const e = mark.edge;
  return `<!-- Generated from theme/theme.json and theme/mark.json by scripts/theme/generate.mjs. Do not edit. -->
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
  <rect width="100" height="100" rx="${mark.tile.radius}" fill="${c.tile}"/>
  <rect x="${e.inset}" y="${e.inset}" width="${100 - 2 * e.inset}" height="${100 - 2 * e.inset}" rx="${e.radius}" fill="none" stroke="${c.edge}" stroke-width="${e.width}"/>
  <path fill="${c.glyph}" d="${mark.glyph}"/>
</svg>
`;
}

export function manifest(theme, app) {
  return (
    JSON.stringify(
      {
        name: app.name,
        short_name: app.name,
        description: app.description,
        id: "/",
        start_url: "/",
        scope: "/",
        display: "standalone",
        background_color: color(theme, theme.browser.manifestBackground),
        theme_color: color(theme, theme.browser.manifestTheme),
        icons: [
          { src: "/icons/icon-192.png", sizes: "192x192", type: "image/png", purpose: "any" },
          { src: "/icons/icon-512.png", sizes: "512x512", type: "image/png", purpose: "any" },
          { src: "/icons/icon-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
          { src: "/favicon.svg", sizes: "any", type: "image/svg+xml", purpose: "any" },
        ],
      },
      null,
      2,
    ) + "\n"
  );
}

/** The theme-color meta tags for index.html, one per colour scheme. */
export function themeColorTags(theme) {
  return ["light", "dark"].map((scheme) => ({
    tag: "meta",
    attrs: {
      name: "theme-color",
      content: color(theme, theme.browser.themeColor[scheme], scheme),
      media: `(prefers-color-scheme: ${scheme})`,
    },
    injectTo: "head",
  }));
}

// Writes only when the content changed, so the dev server does not reload for nothing.
function write(path, content) {
  const buf = Buffer.isBuffer(content) ? content : Buffer.from(content);
  if (existsSync(path) && readFileSync(path).equals(buf)) return false;
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, buf);
  return true;
}

export function generateAll() {
  const { theme, mark, app } = loadTheme();
  const colors = brandColors(theme);
  const pub = join(webRoot, "public");
  write(join(webRoot, "src", "styles", "tokens.css"), tokensCss(theme));
  write(join(pub, "favicon.svg"), faviconSvg(theme, mark));
  write(join(pub, "manifest.webmanifest"), manifest(theme, app));
  write(join(pub, "icons", "icon-192.png"), renderIcon(192, mark, colors, { maskable: false }));
  write(join(pub, "icons", "icon-512.png"), renderIcon(512, mark, colors, { maskable: false }));
  write(join(pub, "icons", "icon-maskable-512.png"), renderIcon(512, mark, colors, { maskable: true }));
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  generateAll();
  console.log("theme generated from", themeDir);
}
