import { Fragment, type ReactNode } from "react";
import { Link } from "react-router-dom";

/*
 * A small Markdown renderer for text written by agents and people: headings,
 * paragraphs, lists (nested), quotes, code, tables, rules, emphasis and links.
 * A link to a path in the app, such as /tutorials/briefs, opens in the app;
 * other links open in a new tab, and only http, https and mailto are linked.
 * It builds React elements, so raw HTML in the text is shown as text and never
 * interpreted. Single line breaks inside a paragraph are kept, as people expect
 * from a text box.
 */

/** Renders plain text pieces, for example to turn "#4" into a ticket link. */
export type TextRenderer = (text: string) => ReactNode;

type Align = "left" | "center" | "right" | undefined;
type Block =
  | { t: "h"; level: number; text: string; id?: string }
  | { t: "p"; text: string }
  | { t: "code"; text: string }
  | { t: "quote"; children: Block[] }
  | { t: "list"; ordered: boolean; start: number; items: Block[][] }
  | { t: "table"; head: string[]; align: Align[]; rows: string[][] }
  | { t: "hr" };

const LIST = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const HEADING = /^\s{0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$/;
const RULE = /^\s{0,3}([-*_])(?:\s*\1){2,}\s*$/;
const QUOTE = /^\s{0,3}>\s?/;
const FENCE = /^\s{0,3}(`{3,}|~{3,})/;
const TABLE_SEP = /^\s*\|?\s*:?-{1,}:?\s*(\|\s*:?-{1,}:?\s*)*\|?\s*$/;

const expand = (line: string) => line.replace(/\t/g, "    ");
const indentOf = (line: string) => expand(line).match(/^ */)![0].length;
const isOrdered = (marker: string) => /\d/.test(marker);

function isTableStart(lines: string[], i: number) {
  return lines[i].includes("|") && i + 1 < lines.length && lines[i + 1].includes("-") && TABLE_SEP.test(lines[i + 1]);
}

function startsBlock(lines: string[], i: number) {
  const line = lines[i];
  return HEADING.test(line) || RULE.test(line) || QUOTE.test(line) || FENCE.test(line) || LIST.test(line) || isTableStart(lines, i);
}

function cells(row: string): string[] {
  let s = row.trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|") && !s.endsWith("\\|")) s = s.slice(0, -1);
  return s.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
}

function parseList(lines: string[], i: number): [Block, number] {
  const first = lines[i].match(LIST)!;
  const base = indentOf(first[1]);
  const ordered = isOrdered(first[2]);
  const items: string[][] = [];
  let item: string[] = [];
  let contentIndent = 0;

  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      // A blank line stays in the list only when the list goes on after it.
      let j = i + 1;
      while (j < lines.length && !lines[j].trim()) j++;
      if (j >= lines.length) break;
      const next = lines[j].match(LIST);
      const sibling = next && indentOf(next[1]) === base && isOrdered(next[2]) === ordered;
      if (!sibling && indentOf(lines[j]) <= base) break;
      item.push("");
      i++;
      continue;
    }
    const m = line.match(LIST);
    const indent = indentOf(line);
    if (m && indent === base) {
      if (isOrdered(m[2]) !== ordered) break;
      item = [m[3]];
      items.push(item);
      contentIndent = base + m[2].length + 1;
      i++;
      continue;
    }
    if (indent > base) {
      item.push(expand(line).slice(Math.min(indent, contentIndent)));
      i++;
      continue;
    }
    // A wrapped line of the item's text, written without indentation.
    if (lines[i - 1].trim() && !startsBlock(lines, i)) {
      item.push(line.trim());
      i++;
      continue;
    }
    break;
  }
  return [{ t: "list", ordered, start: ordered ? parseInt(first[2], 10) : 1, items: items.map(parseBlocks) }, i];
}

function parseBlocks(lines: string[]): Block[] {
  const out: Block[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }

    const fence = line.match(FENCE);
    if (fence) {
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith(fence[1])) body.push(lines[i++]);
      i++;
      out.push({ t: "code", text: body.join("\n") });
      continue;
    }

    const h = line.match(HEADING);
    if (h) {
      out.push({ t: "h", level: h[1].length, text: h[2] });
      i++;
      continue;
    }

    if (RULE.test(line)) {
      out.push({ t: "hr" });
      i++;
      continue;
    }

    if (QUOTE.test(line)) {
      const body: string[] = [];
      while (i < lines.length && lines[i].trim() && (QUOTE.test(lines[i]) || !startsBlock(lines, i))) {
        body.push(lines[i++].replace(QUOTE, ""));
      }
      out.push({ t: "quote", children: parseBlocks(body) });
      continue;
    }

    if (isTableStart(lines, i)) {
      const head = cells(line);
      const align: Align[] = cells(lines[i + 1]).map((c) =>
        c.startsWith(":") && c.endsWith(":") ? "center" : c.endsWith(":") ? "right" : c.startsWith(":") ? "left" : undefined,
      );
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].trim() && lines[i].includes("|")) rows.push(cells(lines[i++]));
      out.push({ t: "table", head, align, rows });
      continue;
    }

    if (LIST.test(line)) {
      const [list, next] = parseList(lines, i);
      out.push(list);
      i = next;
      continue;
    }

    const para: string[] = [line.trim()];
    i++;
    while (i < lines.length && lines[i].trim() && !startsBlock(lines, i)) para.push(lines[i++].trim());
    out.push({ t: "p", text: para.join("\n") });
  }
  return out;
}

const INLINE = new RegExp(
  [
    /(`+)([^`]|[^`][\s\S]*?[^`])\1(?!`)/.source, // 1,2 code
    /\[([^\]\n]+)\]\(\s*<?([^\s()<>]+)>?(?:\s+"[^"]*")?\s*\)/.source, // 3,4 link
    /\*\*(?=\S)([\s\S]*?\S)\*\*/.source, // 5 bold
    /(?<!\w)__(?=\S)([\s\S]*?\S)__(?!\w)/.source, // 6 bold
    /~~(?=\S)([\s\S]*?\S)~~/.source, // 7 strike
    /\*(?=[^\s*])([\s\S]*?[^\s*])\*/.source, // 8 italic
    /(?<!\w)_(?=[^\s_])([\s\S]*?[^\s_])_(?!\w)/.source, // 9 italic
    /(https?:\/\/[^\s<>]*[^\s<>.,;:!?)\]'"])/.source, // 10 bare link
    /\\([\\`*_{}[\]()#+\-.!|~>])/.source, // 11 escaped character
    /(\n)/.source, // 12 line break
  ].join("|"),
  "g",
);

function safeHref(url: string): string | undefined {
  return /^(https?:\/\/|mailto:)/i.test(url) ? url : undefined;
}

/** A path in this app: one leading slash, not "//host" or "/\\host", which browsers treat as another site. */
function appPath(url: string): string | undefined {
  return /^\/(?![/\\])/.test(url) ? url : undefined;
}

function ExternalLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noopener noreferrer">
      {children}
    </a>
  );
}

function inline(text: string, renderText: TextRenderer): ReactNode[] {
  const out: ReactNode[] = [];
  const re = new RegExp(INLINE.source, "g");
  let last = 0;
  let k = 0;
  const plain = (s: string) => {
    if (s) out.push(<Fragment key={k++}>{renderText(s)}</Fragment>);
  };
  for (let m = re.exec(text); m; m = re.exec(text)) {
    plain(text.slice(last, m.index));
    last = m.index + m[0].length;
    const key = k++;
    if (m[2] !== undefined) out.push(<code key={key}>{m[2].trim() || m[2]}</code>);
    else if (m[3] !== undefined) {
      const label = inline(m[3], renderText);
      const path = appPath(m[4]);
      const href = safeHref(m[4]);
      if (path) out.push(<Link key={key} to={path}>{label}</Link>);
      else out.push(href ? <ExternalLink key={key} href={href}>{label}</ExternalLink> : <Fragment key={key}>{label}</Fragment>);
    } else if (m[5] !== undefined || m[6] !== undefined) out.push(<strong key={key}>{inline(m[5] ?? m[6], renderText)}</strong>);
    else if (m[7] !== undefined) out.push(<del key={key}>{inline(m[7], renderText)}</del>);
    else if (m[8] !== undefined || m[9] !== undefined) out.push(<em key={key}>{inline(m[8] ?? m[9], renderText)}</em>);
    else if (m[10] !== undefined) out.push(<ExternalLink key={key} href={m[10]}>{m[10]}</ExternalLink>);
    else if (m[11] !== undefined) plain(m[11]);
    else out.push(<br key={key} />);
  }
  plain(text.slice(last));
  return out;
}

function renderBlocks(blocks: Block[], renderText: TextRenderer): ReactNode[] {
  return blocks.map((b, i) => {
    switch (b.t) {
      case "h": {
        // Headings sit inside cards that have their own title, so they start small.
        const Tag = b.level <= 3 ? "h4" : "h5";
        return (
          <Tag key={i} id={b.id}>
            {inline(b.text, renderText)}
          </Tag>
        );
      }
      case "p":
        return <p key={i}>{inline(b.text, renderText)}</p>;
      case "code":
        return (
          <pre key={i} className="md-code">
            <code>{b.text}</code>
          </pre>
        );
      case "quote":
        return <blockquote key={i}>{renderBlocks(b.children, renderText)}</blockquote>;
      case "hr":
        return <hr key={i} />;
      case "list": {
        const items = b.items.map((item, j) => <li key={j}>{renderBlocks(item, renderText)}</li>);
        return b.ordered ? (
          <ol key={i} start={b.start === 1 ? undefined : b.start}>
            {items}
          </ol>
        ) : (
          <ul key={i}>{items}</ul>
        );
      }
      case "table":
        return (
          <div key={i} className="md-table">
            <table>
              <thead>
                <tr>
                  {b.head.map((c, j) => (
                    <th key={j} style={{ textAlign: b.align[j] }}>
                      {inline(c, renderText)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {b.rows.map((row, r) => (
                  <tr key={r}>
                    {b.head.map((_, j) => (
                      <td key={j} style={{ textAlign: b.align[j] }}>
                        {inline(row[j] ?? "", renderText)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
    }
  });
}

const asText: TextRenderer = (s) => s;

const parse = (text: string) => parseBlocks(text.replace(/\r\n?/g, "\n").split("\n"));

/** A heading's text without Markdown marks: "**Now** and `x`" becomes "Now and x". */
function plainText(text: string) {
  return text
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[*_`]+/g, "")
    .trim();
}

/** Gives each top-level heading an id made from its words, unique in the text. */
function withHeadingIds(blocks: Block[]): Block[] {
  const seen = new Map<string, number>();
  return blocks.map((b) => {
    if (b.t !== "h") return b;
    const base =
      plainText(b.text)
        .toLowerCase()
        .replace(/[^\p{L}\p{N}]+/gu, "-")
        .replace(/^-+|-+$/g, "") || "section";
    const n = seen.get(base) ?? 0;
    seen.set(base, n + 1);
    return { ...b, id: n ? `${base}-${n + 1}` : base };
  });
}

/**
 * A file's Markdown, read as files are written: a paragraph wrapped over
 * several lines is one line, and a picture, which is not loaded, is its
 * description.
 */
function asFile(blocks: Block[]): Block[] {
  const text = (s: string) => s.replace(/!\[([^\]\n]*)\]\([^)\n]*\)/g, (_, alt: string) => (alt.trim() ? `*${alt.trim()}*` : ""));
  return blocks.map((b) => {
    switch (b.t) {
      case "p":
        return { ...b, text: text(b.text.replace(/\\?\n/g, " ")) };
      case "h":
        return { ...b, text: text(b.text) };
      case "quote":
        return { ...b, children: asFile(b.children) };
      case "list":
        return { ...b, items: b.items.map(asFile) };
      default:
        return b;
    }
  });
}

/** A Markdown file as React elements. */
export function markdownFile(text: string): ReactNode[] {
  return renderBlocks(asFile(parse(text)), asText);
}

/** Markdown text as React elements. With headingIds, top-level headings get ids that markdownHeadings links to. */
export function markdown(text: string, renderText: TextRenderer = asText, headingIds = false): ReactNode[] {
  const blocks = parse(text);
  return renderBlocks(headingIds ? withHeadingIds(blocks) : blocks, renderText);
}

/** The text's "##" sections, with the ids markdown(text, …, true) gives their headings. */
export function markdownHeadings(text: string): { id: string; title: string }[] {
  return withHeadingIds(parse(text)).flatMap((b) => (b.t === "h" && b.level === 2 && b.id ? [{ id: b.id, title: plainText(b.text) }] : []));
}

/** One line of Markdown (emphasis, code, links) without block elements. */
export function markdownInline(text: string, renderText: TextRenderer = asText): ReactNode[] {
  return inline(text, renderText);
}
