import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import type { Artifact } from "../api/types";
import { download, fileUrl, isHtml, isPdf } from "../lib/artifacts";
import { useProjectScope } from "./ProjectScope";
import { ShareControls } from "./Sharing";
import { SidePanel } from "./SidePanel";

/**
 * The artifact being viewed. HTML is shown as a page in a fully sandboxed
 * frame: no scripts, no access to this site, and it inherits this site's
 * content policy, so it cannot load anything from the network. A PDF is
 * shown by the browser's own viewer, straight from the API.
 */
export function ArtifactPanel({ artifact, onClose }: { artifact: Artifact; onClose: () => void }) {
  const { t } = useTranslation(["common", "sharing"]);
  const scope = useProjectScope();
  const html = isHtml(artifact.name);
  const pdf = isPdf(artifact);
  const [source, setSource] = useState(false);
  const [copied, setCopied] = useState(false);
  const [sharing, setSharing] = useState(false);
  // Only the project's owner decides what leaves the project.
  const mayShare = scope.project?.role === "owner";
  const body = useRef<HTMLDivElement>(null);
  const ticket = scope.tickets?.find((tk) => tk.id === artifact.ticket_id);

  useEffect(() => {
    setSource(false);
    setCopied(false);
    setSharing(false);
  }, [artifact.id]);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(artifact.content);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard unavailable */
    }
  };

  return (
    <SidePanel
      label={t("artifact.label", { name: artifact.name })}
      focusKey={artifact.id}
      onClose={onClose}
      title={
        <>
          <strong className="mono" title={artifact.name}>
            {artifact.name}
          </strong>
          {ticket && artifact.ticket_id !== scope.ticketId && (
            <Link to={`/tickets/${ticket.id}`} className="small">
              {t("artifact.fromTicket", { number: ticket.number })}
            </Link>
          )}
          {artifact.schedule_id && (
            <Link to={`/schedules/${artifact.schedule_id}`} className="small">
              {t("artifact.fromSchedule", { name: artifact.schedule_name })}
            </Link>
          )}
        </>
      }
      actions={
        <>
          {html && (
            <button type="button" className="btn btn-small" aria-pressed={source} onClick={() => setSource((v) => !v)}>
              {source ? t("artifact.page") : t("artifact.source")}
            </button>
          )}
          {pdf ? (
            <>
              <a className="btn btn-small" href={fileUrl(artifact)} target="_blank" rel="noreferrer">
                {t("artifact.openInNewTab")}
              </a>
              <a className="btn btn-small" href={fileUrl(artifact)} download={artifact.name.split("/").pop()}>
                {t("artifact.download")}
              </a>
            </>
          ) : (
            <>
              <button type="button" className="btn btn-small" onClick={() => void copy()}>
                {copied ? t("artifact.copied") : t("artifact.copy")}
              </button>
              <button type="button" className="btn btn-small" onClick={() => download(artifact.name, artifact.content)}>
                {t("artifact.download")}
              </button>
            </>
          )}
          {mayShare && (
            <button type="button" className="btn btn-small" aria-pressed={sharing} onClick={() => setSharing((v) => !v)}>
              {sharing ? t("sharing:closeShare") : t("sharing:share")}
            </button>
          )}
          <button type="button" className="btn btn-small" onClick={() => void body.current?.requestFullscreen?.()}>
            {t("artifact.fullScreen")}
          </button>
        </>
      }
    >
      {sharing && mayShare && <ShareControls artifact={artifact} />}
      <div className="artifact-body" ref={body}>
        {pdf ? (
          <iframe key={artifact.id} title={artifact.name} src={fileUrl(artifact)} />
        ) : html && !source ? (
          <iframe
            key={artifact.id}
            title={artifact.name}
            sandbox="allow-popups allow-popups-to-escape-sandbox"
            srcDoc={artifact.content}
          />
        ) : (
          <pre className="artifact-source">{artifact.content}</pre>
        )}
      </div>
    </SidePanel>
  );
}
