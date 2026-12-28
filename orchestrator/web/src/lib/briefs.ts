import type { BriefFileInput, Proposal } from "../api/types";
import i18n, { locale } from "../i18n";
import { statusLabel } from "./tickets";

/** What a brief file may be. The server checks again and has the final word. */
export const BRIEF_ACCEPT = ".md,.markdown,.txt,.pdf,text/plain,text/markdown,application/pdf";
export const BRIEF_MAX_FILES = 10;
export const BRIEF_MAX_FILE_BYTES = 10 * 1024 * 1024;

export function briefFileProblem(f: File): string | undefined {
  if (!/\.(md|markdown|txt|pdf)$/i.test(f.name) && !["text/plain", "text/markdown", "application/pdf"].includes(f.type)) {
    return i18n.t("briefFile.wrongType", { name: f.name });
  }
  if (f.size === 0) return i18n.t("briefFile.empty", { name: f.name });
  if (f.size > BRIEF_MAX_FILE_BYTES) return i18n.t("briefFile.tooLarge", { name: f.name });
  return undefined;
}

function base64(f: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => {
      const url = String(r.result);
      resolve(url.slice(url.indexOf(",") + 1));
    };
    r.onerror = () => reject(new Error(i18n.t("briefFile.readFailed", { name: f.name })));
    r.readAsDataURL(f);
  });
}

/** Files as the API takes them: base64 contents with their names. */
export async function briefFiles(files: readonly File[]): Promise<BriefFileInput[]> {
  return Promise.all(
    files.map(async (f) => {
      const input: BriefFileInput = { name: f.name, data: await base64(f) };
      if (f.type) input.media_type = f.type;
      return input;
    }),
  );
}

export function formatBytes(n: number): string {
  const num = (v: number, digits = 0) =>
    new Intl.NumberFormat(locale(), {
      minimumFractionDigits: digits,
      maximumFractionDigits: digits,
      useGrouping: false,
    }).format(v);
  if (n < 1024) return i18n.t("bytes.b", { n: num(n) });
  if (n < 1024 * 1024) return i18n.t("bytes.kb", { n: num(Math.round(n / 1024)) });
  return i18n.t("bytes.mb", { n: num(n / 1024 / 1024, 1) });
}

/** The state of a proposal in words, as the server worked it out. */
export function proposalStateLabel(p: Proposal): string {
  switch (p.state) {
    case "waiting":
      return i18n.t("proposal.waitsFor", { list: p.waits_for.join(", ") });
    case "next":
      return i18n.t("proposal.upNext");
    case "open":
      return p.ticket_status ? statusLabel(p.ticket_status) : i18n.t("proposal.open");
    default:
      return statusLabel(p.state);
  }
}

/** Status-badge tone key for a proposal: an open ticket shows its own status. */
export function proposalTone(p: Proposal): string {
  if (p.state === "open" && p.ticket_status) return p.ticket_status;
  if (p.state === "next" || p.state === "waiting" || p.state === "proposed") return "pending";
  return p.state;
}
