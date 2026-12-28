// Numbers, money, durations and dates in the active language (see i18n/index.ts).
// Amounts are always US dollars, which is what the API reports; only how they are
// written follows the language.
import i18n, { locale } from "../i18n";

// Intl formatters are costly to build: one per language and set of options.
type Formatter = Intl.NumberFormat | Intl.DateTimeFormat | Intl.RelativeTimeFormat | Intl.ListFormat;
const formatters = new Map<string, Formatter>();

function cached<T extends Formatter>(
  id: string,
  make: (lng: string) => T,
): T {
  const key = `${locale()}|${id}`;
  let f = formatters.get(key) as T | undefined;
  if (!f) {
    f = make(locale());
    formatters.set(key, f);
  }
  return f;
}

const usd = (min: number, max: number) =>
  cached(`usd${min}${max}`, (lng) =>
    new Intl.NumberFormat(lng, { style: "currency", currency: "USD", minimumFractionDigits: min, maximumFractionDigits: max }),
  );

const none = () => i18n.t("format.none");

/** USD with enough precision to show fractions of a cent. */
export function formatUSD(n: number | undefined | null): string {
  if (n === undefined || n === null || !Number.isFinite(n)) return none();
  const abs = Math.abs(n);
  if (abs === 0) return usd(2, 2).format(0);
  if (abs >= 0.1) return usd(2, 2).format(n);
  if (abs >= 0.01) return usd(3, 3).format(n);
  if (abs >= 0.0001) return usd(4, 4).format(n);
  return (n > 0 ? "<" : ">") + usd(4, 4).format(n > 0 ? 0.0001 : -0.0001);
}

/** Budgets are usually round numbers; drop the cents when there are none. */
export function formatBudget(n: number): string {
  return Number.isInteger(n) ? usd(0, 0).format(n) : usd(2, 2).format(n);
}

export function formatCount(n: number): string {
  return Math.abs(n) < 10_000
    ? cached("plain", (lng) => new Intl.NumberFormat(lng)).format(n)
    : cached("compact", (lng) => new Intl.NumberFormat(lng, { notation: "compact", maximumFractionDigits: 1 })).format(n);
}

/** A file's size: "812 bytes", "3.4 MB". */
export function formatSize(bytes: number): string {
  const [n, unit] = bytes < 1000 ? [bytes, "byte"] : bytes < 1_000_000 ? [bytes / 1000, "kilobyte"] : [bytes / 1_000_000, "megabyte"];
  return new Intl.NumberFormat(locale(), {
    style: "unit",
    unit,
    unitDisplay: unit === "byte" ? "long" : "short",
    maximumFractionDigits: n < 10 && unit !== "byte" ? 1 : 0,
  }).format(n);
}

/** A ratio (0–1) as a percentage. */
export function formatPercent(ratio: number): string {
  if (ratio === 0) return cached("pct0", (lng) => new Intl.NumberFormat(lng, { style: "percent" })).format(0);
  if (ratio < 0.001) return "<" + cached("pct1", (lng) => new Intl.NumberFormat(lng, { style: "percent", maximumFractionDigits: 1 })).format(0.001);
  const digits = ratio < 0.1 ? 1 : 0;
  return cached(`pct${digits}`, (lng) =>
    new Intl.NumberFormat(lng, { style: "percent", minimumFractionDigits: 0, maximumFractionDigits: digits }),
  ).format(ratio);
}

/** A short duration: "850ms", "12s", "3m 05s", "2h 10m", "3d 4h" (units from the locale files). */
export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return none();
  if (seconds < 1) return i18n.t("format.duration.ms", { ms: Math.round(seconds * 1000) });
  if (seconds < 60) {
    const s = seconds < 10 ? seconds.toFixed(1).replace(/\.0$/, "") : String(Math.round(seconds));
    return i18n.t("format.duration.s", { s });
  }
  const s = Math.round(seconds);
  const m = Math.floor(s / 60);
  const pad = (n: number) => String(n).padStart(2, "0");
  if (m < 60) return i18n.t("format.duration.ms2", { m, s: pad(s % 60) });
  const h = Math.floor(m / 60);
  if (h < 24) return i18n.t("format.duration.hm", { h, m: pad(m % 60) });
  return i18n.t("format.duration.dh", { d: Math.floor(h / 24), h: h % 24 });
}

export function formatRelative(iso: string, now = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const diff = (t - now) / 1000;
  const abs = Math.abs(diff);
  if (abs < 45) return i18n.t("format.justNow");
  const rtf = cached("rtf", (lng) => new Intl.RelativeTimeFormat(lng, { numeric: "auto", style: "short" }));
  if (abs < 3600) return rtf.format(Math.round(diff / 60), "minute");
  if (abs < 86_400) return rtf.format(Math.round(diff / 3600), "hour");
  if (abs < 86_400 * 30) return rtf.format(Math.round(diff / 86_400), "day");
  if (abs < 86_400 * 365) return rtf.format(Math.round(diff / (86_400 * 30)), "month");
  return rtf.format(Math.round(diff / (86_400 * 365)), "year");
}

let ZONE: string | undefined;

/** The timezone this browser reports, e.g. "Europe/Berlin". */
export function browserTimeZone(): string {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
}

/**
 * Show dates and times in the user's chosen timezone instead of the
 * browser's. An unknown name leaves the browser's zone in use.
 */
export function setDisplayTimeZone(timeZone: string | undefined) {
  try {
    const tz = timeZone || undefined;
    new Intl.DateTimeFormat(undefined, { timeZone: tz }); // throws on an unknown zone
    ZONE = tz;
  } catch {
    /* keep the current zone */
  }
}

/** The signed-in user's timezone, from their settings; the browser's until it is known. */
export function displayTimeZone(): string {
  return ZONE ?? browserTimeZone();
}

/**
 * English dates are written day first on a 24-hour clock ("Fri 27 Nov 08:00"),
 * the way the server writes them in schedule and ticket text, so the two never
 * sit side by side in different orders.
 */
const DATE_LOCALE: Record<string, string> = { en: "en-GB" };

/** A date format in the given (or display) timezone, falling back to the browser's zone if the name is unknown. */
function dateFormat(id: string, options: Intl.DateTimeFormatOptions, timeZone: string | undefined, lngOverride?: string) {
  return cached(`${id}|${timeZone ?? ""}|${lngOverride ?? ""}`, (lng) => {
    const l = lngOverride ?? DATE_LOCALE[lng] ?? lng;
    try {
      return new Intl.DateTimeFormat(l, { ...options, timeZone: timeZone || undefined });
    } catch {
      return new Intl.DateTimeFormat(l, options);
    }
  });
}

const TIME = { hour: "2-digit", minute: "2-digit", hourCycle: "h23" } as const;
const START_PARTS = {
  full: { weekday: "short", day: "numeric", month: "short", ...TIME },
  day: { weekday: "short", ...TIME },
  date: { day: "numeric", month: "short", ...TIME },
  time: TIME,
} as const satisfies Record<string, Intl.DateTimeFormatOptions>;

/** A start time on the clock of the given timezone: "Mon 23 Nov, 07:30". */
export function formatStart(iso: string, timeZone: string): string {
  const t = Date.parse(iso);
  return Number.isNaN(t) ? iso : dateFormat("full", START_PARTS.full, timeZone).format(t);
}

/**
 * The same, as short as it can be said: "07:30" today, "Mon 07:30" within the
 * week, "23 Nov 07:30" beyond it.
 */
export function formatStartShort(iso: string, timeZone: string, now = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  // A calendar-day key in that timezone; en-CA gives a stable YYYY-MM-DD whatever the language.
  const key = dateFormat("key", { year: "numeric", month: "2-digit", day: "2-digit" }, timeZone, "en-CA");
  if (key.format(t) === key.format(now)) return dateFormat("time", START_PARTS.time, timeZone).format(t);
  const near = Math.abs(t - now) < 6 * 86_400_000;
  return near
    ? dateFormat("day", START_PARTS.day, timeZone).format(t)
    : dateFormat("date", START_PARTS.date, timeZone).format(t);
}

/** A moment: "27 Nov, 08:00", with the year when it is not this year: "27 Nov 2025, 08:00". */
export function formatDateTime(iso: string, now = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  const year = dateFormat("year", { year: "numeric" }, ZONE);
  const sameYear = year.format(t) === year.format(now);
  return dateFormat(
    sameYear ? "abs" : "absy",
    { day: "numeric", month: "short", ...(sameYear ? {} : { year: "numeric" }), ...TIME },
    ZONE,
  ).format(t);
}

export function formatClock(iso: string): string {
  const t = Date.parse(iso);
  return Number.isNaN(t) ? "" : dateFormat("clock", { ...TIME, second: "2-digit" }, ZONE).format(t);
}

/** A calendar day given as "YYYY-MM-DD", e.g. for chart axes: "23 Nov", or "Mon 23 Nov" when long (English). */
export function formatDayKey(key: string, long = false): string {
  // Midnight on the browser's clock, formatted on the same clock, so the day never shifts.
  return dateFormat(
    long ? "daylong" : "day",
    long ? { weekday: "short", month: "short", day: "numeric" } : { month: "short", day: "numeric" },
    undefined,
  ).format(new Date(`${key}T00:00:00`));
}

/** "a, b and c" in the active language. */
export function formatList(items: string[]): string {
  return cached("list", (lng) => new Intl.ListFormat(lng, { style: "long", type: "conjunction" })).format(items);
}

/** Upper-cases the first letter in the active language; scripts without case are left as they are. */
export function capitalize(s: string): string {
  return s.charAt(0).toLocaleUpperCase(locale()) + s.slice(1);
}

/**
 * "story_review" -> "Story review". Only a fallback for codes that have no translation:
 * known codes (statuses, stages) get their text from the locale files.
 */
export function humanize(s: string): string {
  const spaced = s.replace(/[_-]+/g, " ").trim();
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

export function pretty(value: unknown): string {
  if (typeof value === "string") return value;
  try {
    return JSON.stringify(value, null, 2) ?? String(value);
  } catch {
    return String(value);
  }
}

// Twelve hues spread around the colour wheel, ordered so neighbours in the
// list look different.
const AGENT_HUES = [221, 12, 152, 280, 38, 190, 330, 96, 256, 172, 350, 62];

/**
 * The hue for an agent's name. Agents get hues by their position in the
 * registry (which lists them oldest first), so every agent has its own colour
 * and keeps it when new agents are added. Unknown names fall back to a hash.
 */
export function agentHue(slug: string, known: readonly string[]): number {
  let i = known.indexOf(slug);
  if (i < 0) {
    i = 0;
    for (const ch of slug) i = (i * 31 + ch.charCodeAt(0)) >>> 0;
  }
  return AGENT_HUES[i % AGENT_HUES.length]!;
}
