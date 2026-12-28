import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { fetchFile } from "../api/client";
import type { Artifact } from "../api/types";
import { formatCount, formatSize } from "../lib/format";
import {
  formatJson,
  hasSource,
  highlight,
  parseTable,
  previewKind,
  RICH_TEXT_MAX,
  ROWS_MAX,
  type PreviewKind,
} from "../lib/preview";
import { markdownFile } from "../lib/markdown";
import { ScrollX } from "./ScrollX";
import { Loading, Prose } from "./ui";

/** A file to show: an artifact, or something that was shared. */
export type PreviewFile = {
  /** Changes when another file is shown. */
  id: string;
  name: string;
  /** A working document, such as a story: Markdown whatever its name. */
  document?: boolean;
  /** Its type, for a file shown from its bytes: a PDF, a picture or a font. */
  media?: string;
  /** Where its bytes are. */
  src: string;
  text: string;
  /** Why there is no text, and the file's size. */
  missing?: Artifact["not_shown"];
  size?: number;
};

export function kindOf(file: Pick<PreviewFile, "name" | "document" | "media">): PreviewKind {
  return file.document ? "markdown" : previewKind(file.name, file.media);
}

/** Whether there is text to copy, and a source to switch to. */
export function textOf(file: PreviewFile): { hasText: boolean; hasSource: boolean } {
  const hasText = !file.media && !file.missing;
  return { hasText, hasSource: hasText && hasSource(kindOf(file)) };
}

/**
 * Shows a file as what it is. Nothing in it can run: a page is in a frame
 * without scripts that inherits this site's content policy, a drawing is
 * an image, Markdown never becomes HTML, and code is escaped.
 */
export function FilePreview({ file, source }: { file: PreviewFile; source: boolean }) {
  const { t } = useTranslation();
  const kind = kindOf(file);
  const { text } = file;

  // A picture, font or PDF is shown from its bytes, unless even those are not sent.
  if (file.missing && !(file.media && file.missing !== "too_large_to_send")) {
    return (
      <Note
        title={t(`preview.missing.${file.missing}.title`)}
        body={t(`preview.missing.${file.missing}.body`, { size: file.size === undefined ? "" : formatSize(file.size) })}
      />
    );
  }
  if (kind === "pdf") return <iframe key={file.id} title={file.name} src={file.src} />;
  if (kind === "image") return <Picture key={file.id} name={file.name} src={file.src} />;
  if (kind === "font") return <FontSample key={file.id} src={file.src} />;
  if (!source) {
    if (kind === "page") {
      return (
        <iframe key={file.id} title={file.name} sandbox="allow-popups allow-popups-to-escape-sandbox" srcDoc={text} />
      );
    }
    if (kind === "drawing") {
      return <Picture key={file.id} name={file.name} src={`data:image/svg+xml;charset=utf-8,${encodeURIComponent(text)}`} />;
    }
    if (kind === "table") return <Table name={file.name} text={text} />;
  }
  if (text.length > RICH_TEXT_MAX && kind !== "text") {
    return (
      <div className="preview-column">
        <p className="preview-note">{t("preview.plain", { size: formatSize(new Blob([text]).size) })}</p>
        <pre className="artifact-source">{text}</pre>
      </div>
    );
  }
  if (kind === "markdown" && !source) {
    return (
      <div className="preview-scroll">
        {file.document ? (
          <Prose text={text} className="preview-prose" />
        ) : (
          <div className="prose preview-prose">{markdownFile(text)}</div>
        )}
      </div>
    );
  }
  if (kind === "text") return <pre className="artifact-source">{text}</pre>;
  return <Code name={file.document ? "document.md" : file.name} text={(kind === "json" && !source && formatJson(text)) || text} />;
}

function Note({ title, body }: { title: string; body: ReactNode }) {
  return (
    <div className="preview-center">
      <div className="preview-missing" role="status">
        <strong>{title}</strong>
        <p className="muted">{body}</p>
      </div>
    </div>
  );
}

function Picture({ name, src }: { name: string; src: string }) {
  const { t } = useTranslation();
  const [size, setSize] = useState<string>();
  const [failed, setFailed] = useState(false);
  if (failed) return <Note title={t("preview.failed.title")} body={t("preview.failed.body")} />;
  return (
    <figure className="preview-picture">
      <img
        src={src}
        alt={name}
        onLoad={(e) => {
          const { naturalWidth: w, naturalHeight: h } = e.currentTarget;
          if (w && h) setSize(t("preview.pixels", { width: formatCount(w), height: formatCount(h) }));
        }}
        onError={() => setFailed(true)}
      />
      {size && <figcaption className="muted small">{size}</figcaption>}
    </figure>
  );
}

const FONT_SIZES = [40, 28, 20, 16, 13];
/** A line in each script, shown only if the font has its letters. */
const SCRIPTS = ["latin", "hebrew", "cyrillic", "greek", "arabic"] as const;

/** Whether a font draws all of a text itself: then what stands in for missing letters makes no difference. */
function covers(family: string, text: string): boolean {
  const c = document.createElement("canvas").getContext("2d");
  if (!c) return true;
  const width = (fallback: string, s: string) => {
    c.font = `72px "${family}", ${fallback}`;
    return c.measureText(s).width;
  };
  return [...new Set(text.replace(/\s/g, ""))].every((ch) => width("monospace", ch) === width("serif", ch));
}

let fonts = 0;

function FontSample({ src }: { src: string }) {
  const { t } = useTranslation();
  const [state, setState] = useState<"loading" | "failed" | { family: string; scripts: string[] }>("loading");
  useEffect(() => {
    let live = true;
    let face: FontFace | undefined;
    void (async () => {
      try {
        const family = `preview-${++fonts}`;
        const bytes = await (await fetchFile(src)).arrayBuffer();
        face = new FontFace(family, bytes);
        await face.load();
        if (!live) return;
        document.fonts.add(face);
        setState({ family, scripts: SCRIPTS.filter((s) => covers(family, t(`preview.font.${s}`))) });
      } catch {
        if (live) setState("failed");
      }
    })();
    return () => {
      live = false;
      if (face) document.fonts.delete(face);
    };
  }, [src, t]);
  if (state === "loading") return <Loading />;
  if (state === "failed") return <Note title={t("preview.failed.title")} body={t("preview.failed.body")} />;
  if (state.scripts.length === 0) return <Note title={t("preview.font.noLetters")} body={t("preview.font.noLettersBody")} />;
  const main = t(`preview.font.${state.scripts[0] as (typeof SCRIPTS)[number]}`);
  return (
    <div className="preview-scroll preview-font" style={{ fontFamily: `"${state.family}"` }}>
      {state.scripts.map((s) => (
        <p key={s} dir="auto" className="preview-font-script">
          {t(`preview.font.${s as (typeof SCRIPTS)[number]}`)}
        </p>
      ))}
      {covers(state.family, t("preview.font.digits")) && <p className="preview-font-script">{t("preview.font.digits")}</p>}
      <hr />
      {FONT_SIZES.map((px) => (
        <div key={px} className="preview-font-size">
          <span className="muted small">{px}</span>
          <span dir="auto" style={{ fontSize: `${px}px` }}>
            {main}
          </span>
        </div>
      ))}
    </div>
  );
}

function Table({ name, text }: { name: string; text: string }) {
  const { t } = useTranslation();
  const [head, ...rows] = useMemo(() => parseTable(name, text), [name, text]);
  if (!head) return <Note title={t("preview.emptyFile")} body="" />;
  const columns = Math.max(head.length, ...rows.slice(0, ROWS_MAX).map((r) => r.length));
  const across = Array.from({ length: columns }, (_, i) => i);
  return (
    <div className="preview-column">
      {rows.length > ROWS_MAX && (
        <p className="preview-note">{t("preview.rows", { shown: formatCount(ROWS_MAX), all: formatCount(rows.length) })}</p>
      )}
      <div className="preview-scroll">
        <ScrollX label={name}>
          <table className="table preview-table">
            <thead>
              <tr>
                {across.map((i) => (
                  <th key={i} dir="auto">
                    {head[i]}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.slice(0, ROWS_MAX).map((r, n) => (
                <tr key={n}>
                  {across.map((i) => (
                    <td key={i} dir="auto">
                      {r[i]}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      </div>
    </div>
  );
}

/** Code with line numbers; the colours come a moment later, once the highlighter is there. */
function Code({ name, text }: { name: string; text: string }) {
  const body = text.replace(/\r\n?/g, "\n").replace(/\n$/, "");
  const [coloured, setColoured] = useState<{ of: string; html?: string }>();
  useEffect(() => {
    let live = true;
    highlight(name, body).then(
      (html) => live && setColoured({ of: body, html }),
      () => undefined, // it stays plain
    );
    return () => {
      live = false;
    };
  }, [name, body]);
  const numbers = useMemo(() => Array.from({ length: body.split("\n").length }, (_, i) => i + 1).join("\n"), [body]);
  return (
    <div className="preview-code" tabIndex={0} role="region" aria-label={name}>
      <pre className="preview-lines" aria-hidden="true">
        {numbers}
      </pre>
      {coloured?.of === body && coloured.html !== undefined ? (
        <pre className="preview-text">
          <code dangerouslySetInnerHTML={{ __html: coloured.html }} />
        </pre>
      ) : (
        <pre className="preview-text">
          <code>{body}</code>
        </pre>
      )}
    </div>
  );
}
