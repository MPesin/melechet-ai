import { API_BASE } from "../api/client";
import type { Artifact } from "../api/types";

export function isHtml(path: string): boolean {
  return /\.html?$/i.test(path);
}

export function isPdf(a: Pick<Artifact, "media_type">): boolean {
  return a.media_type === "application/pdf";
}

/** Where the file itself is served, for artifacts whose content is not text. */
export function fileUrl(a: Pick<Artifact, "id">): string {
  return `${API_BASE}/artifacts/${a.id}/file`;
}

/** Made to be read as a page or document, rather than as source. */
function isDocument(a: Artifact): boolean {
  return isHtml(a.name) || isPdf(a);
}

/** The icon that says what opening an artifact shows: a page, a document, a picture, a font, or text. */
export function artifactMark(a: Artifact): "filePage" | "fileDocument" | "fileImage" | "fileFont" | "fileText" {
  if (a.media_type?.startsWith("image/") || /\.svg$/i.test(a.name)) return "fileImage";
  if (a.media_type?.startsWith("font/")) return "fileFont";
  return isPdf(a) ? "fileDocument" : isHtml(a.name) ? "filePage" : "fileText";
}

/** Pages and documents first, then by path: what was made to be read comes before source files. */
export function sortArtifacts(list: readonly Artifact[]): Artifact[] {
  return [...list].sort(
    (a, b) => Number(isDocument(b)) - Number(isDocument(a)) || a.name.localeCompare(b.name),
  );
}

/** Saves text as a file on the user's device. */
export function download(path: string, content: string) {
  const url = URL.createObjectURL(new Blob([content], { type: "text/plain;charset=utf-8" }));
  const a = document.createElement("a");
  a.href = url;
  a.download = path.split("/").pop() || "file.txt";
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}
