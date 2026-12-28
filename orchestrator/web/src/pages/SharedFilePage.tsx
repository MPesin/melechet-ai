import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router-dom";
import { API_BASE, fetchFile } from "../api/client";
import { FilePreview, textOf, type PreviewFile } from "../components/FilePreview";
import { Footer } from "../components/Footer";
import { ErrorNote, Loading } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { asText, TEXT_MAX } from "../lib/preview";

/** The file name in a Content-Disposition header, plain or encoded (RFC 2231). */
function nameIn(disposition: string | null): string {
  const encoded = /filename\*=utf-8''([^;]+)/i.exec(disposition ?? "");
  if (encoded) return decodeURIComponent(encoded[1]);
  const plain = /filename=(?:"((?:[^"\\]|\\.)*)"|([^;]+))/i.exec(disposition ?? "");
  return plain ? (plain[1]?.replace(/\\(.)/g, "$1") ?? plain[2].trim()) : "";
}

const FONT = /\.(ttf|otf|woff2?)$/i;

/** What a share gives says what it is in its headers; only text is read here. */
async function load(src: string): Promise<PreviewFile> {
  const head = await fetchFile(src, "HEAD");
  const name = nameIn(head.headers.get("Content-Disposition"));
  const size = Number(head.headers.get("Content-Length") ?? 0);
  const type = head.headers.get("Content-Type") ?? "";
  const file: PreviewFile = { id: src, name, src, size, text: "" };
  if (type.startsWith("image/") || type === "application/pdf") return { ...file, media: type };
  if (FONT.test(name)) return { ...file, media: "font/" + FONT.exec(name)![1].toLowerCase() };
  if (size > TEXT_MAX) return { ...file, missing: "too_large" };
  const text = asText(await (await fetchFile(src)).arrayBuffer());
  return text === undefined ? { ...file, missing: "binary" } : { ...file, text };
}

function SharedFile({ src, back }: { src: string; back?: boolean }) {
  const { t } = useTranslation(["sharing", "common"]);
  const q = useQuery(() => load(src), [src]);
  const [source, setSource] = useState(false);
  const body = useRef<HTMLDivElement>(null);
  const file = q.data;
  return (
    <>
      {back && (
        <Link to="/shared" className="small">
          {t("page.title")}
        </Link>
      )}
      <div className="page-head shared-head">
        <h1 className="mono">{file?.name ?? t("file.title")}</h1>
        {file && (
          <div className="artifact-actions">
            {textOf(file).hasSource && (
              <button type="button" className="btn btn-small" aria-pressed={source} onClick={() => setSource((v) => !v)}>
                {source ? t("common:artifact.page") : t("common:artifact.source")}
              </button>
            )}
            <button type="button" className="btn btn-small" onClick={() => void body.current?.requestFullscreen?.()}>
              {t("common:artifact.fullScreen")}
            </button>
            <a className="btn btn-small btn-primary" href={src} download={file.name}>
              {t("common:artifact.download")}
            </a>
          </div>
        )}
      </div>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {file && (
        <div className="artifact-body shared-body" ref={body}>
          <FilePreview file={file} source={source} />
        </div>
      )}
    </>
  );
}

/** Something another person shared with the reader. */
export function SharedWithMeFilePage() {
  const { id = "" } = useParams();
  return (
    <div className="page">
      <SharedFile src={`${API_BASE}/shares/${encodeURIComponent(id)}/file`} back />
    </div>
  );
}

/** What a link shows to anyone who holds it. It asks for nothing but the file. */
export function PublicFilePage() {
  const { t } = useTranslation(["sharing", "common"]);
  const { token = "" } = useParams();
  return (
    <div className="shared-page">
      <header className="shared-brand">
        <img src="/favicon.svg" alt="" width="28" height="28" />
        <span>{t("file.sharedWith", { app: t("common:app.name") })}</span>
      </header>
      <main>
        <SharedFile src={`/s/${encodeURIComponent(token)}/file`} />
      </main>
      <Footer />
    </div>
  );
}
