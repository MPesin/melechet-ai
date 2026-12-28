// How a file is shown, decided by its name, and what its text is turned into.

/** What a preview shows. The last two are text: with a language's colours, or plain. */
export type PreviewKind = "pdf" | "image" | "font" | "page" | "drawing" | "markdown" | "table" | "json" | "code" | "text";

/** Longer text is shown plain: colouring it would hold up the browser. */
export const RICH_TEXT_MAX = 300_000;
/** The most text shown at all; the server keeps no more than this for an artifact. */
export const TEXT_MAX = 1 << 20;
/** The most rows of a table drawn at once. */
export const ROWS_MAX = 1000;

const extension = (name: string) => /\.([^./]+)$/.exec(name)?.[1].toLowerCase() ?? "";

const BY_EXTENSION: Record<string, PreviewKind> = {
  html: "page",
  htm: "page",
  svg: "drawing",
  md: "markdown",
  markdown: "markdown",
  csv: "table",
  tsv: "table",
  json: "json",
  webmanifest: "json",
  geojson: "json",
  txt: "text",
  log: "text",
};

export function previewKind(name: string, media?: string): PreviewKind {
  if (media === "application/pdf") return "pdf";
  if (media?.startsWith("image/")) return "image";
  if (media?.startsWith("font/")) return "font";
  return BY_EXTENSION[extension(name)] ?? "code";
}

/** Whether the preview differs from the file's text, so that the text is worth a button. */
export function hasSource(kind: PreviewKind): boolean {
  return kind === "page" || kind === "drawing" || kind === "markdown" || kind === "table" || kind === "json";
}

/** Names the highlighter does not know by themselves. */
const LANGUAGES: Record<string, string> = {
  webmanifest: "json",
  geojson: "json",
  jsonl: "json",
  vue: "xml",
  svelte: "xml",
  astro: "xml",
  env: "ini",
  conf: "ini",
  mod: "go",
};

/**
 * A program's text as HTML with colours, or undefined when its language is not
 * known. The highlighter is loaded the first time it is needed. It escapes the
 * text, so nothing in a file becomes markup.
 */
export async function highlight(name: string, text: string): Promise<string | undefined> {
  const hljs = (await import("./highlighter")).default;
  const file = name.split("/").pop()!.toLowerCase();
  const ext = extension(name) || file;
  const language = [LANGUAGES[ext], ext, file.split(".")[0]].find((l) => l && hljs.getLanguage(l));
  return language ? hljs.highlight(text, { language, ignoreIllegals: true }).value : undefined;
}

/**
 * JSON with one value on each line. It moves only the space between values, so
 * long numbers and repeated names stay as they are in the file. Undefined when
 * the text is not valid JSON.
 */
export function formatJson(text: string): string | undefined {
  try {
    JSON.parse(text);
  } catch {
    return undefined;
  }
  let out = "";
  let depth = 0;
  const line = () => "\n" + "  ".repeat(depth);
  // Strings whole, then brackets, separators, and anything else up to one.
  const tokens = text.match(/"(?:[^"\\]|\\.)*"|[[\]{},:]|[^\s"[\]{},:]+/g) ?? [];
  tokens.forEach((t, i) => {
    if (t === "{" || t === "[") {
      out += t;
      depth++;
      if (tokens[i + 1] !== "}" && tokens[i + 1] !== "]") out += line();
    } else if (t === "}" || t === "]") {
      depth--;
      if (tokens[i - 1] !== "{" && tokens[i - 1] !== "[") out += line();
      out += t;
    } else if (t === ",") out += t + line();
    else if (t === ":") out += ": ";
    else out += t;
  });
  return out + "\n";
}

/** The rows of a table file. Values in quotes may hold separators, line breaks and doubled quotes. */
export function parseTable(name: string, text: string): string[][] {
  const first = text.slice(0, text.search(/[\r\n]|$/));
  const count = (s: string) => first.split(s).length;
  const separator =
    extension(name) === "tsv" ? "\t" : [",", ";", "\t"].reduce((best, s) => (count(s) > count(best) ? s : best));
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  const endCell = () => {
    row.push(cell);
    cell = "";
  };
  const endRow = () => {
    endCell();
    if (row.length > 1 || row[0] !== "") rows.push(row);
    row = [];
  };
  for (let i = text.charCodeAt(0) === 0xfeff ? 1 : 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c !== '"') cell += c;
      else if (text[i + 1] === '"') cell += text[++i];
      else quoted = false;
    } else if (c === '"' && cell === "") quoted = true;
    else if (c === separator) endCell();
    else if (c === "\n" || c === "\r") {
      if (c === "\r" && text[i + 1] === "\n") i++;
      endRow();
    } else cell += c;
  }
  if (cell !== "" || row.length) endRow();
  return rows;
}

/** A file's bytes as text, or undefined when they are not text. */
export function asText(bytes: ArrayBuffer): string | undefined {
  try {
    const text = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    return text.includes("\0") ? undefined : text;
  } catch {
    return undefined;
  }
}
