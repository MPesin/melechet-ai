import { useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { api, API_BASE } from "../api/client";
import type { Artifact, Share } from "../api/types";
import { useQuery } from "../hooks/useQuery";
import { useAction, useMissing } from "../hooks/util";
import { useConfirm } from "./Confirm";
import { Chip, Empty, ErrorNote, Loading, MissingNote, RelTime } from "./ui";

/** Where what was shared with the reader is served. */
export function shareFileUrl(s: Pick<Share, "id">): string {
  return `${API_BASE}/shares/${s.id}/file`;
}

/**
 * The owner's controls for sharing one artifact outside its project: with a
 * person by email, or through a link. A link's address is shown once, when
 * it is made.
 */
export function ShareControls({ artifact }: { artifact: Artifact }) {
  const { t } = useTranslation(["sharing", "common"]);
  const q = useQuery(() => api.listArtifactShares(artifact.id), [artifact.id]);
  const act = useAction();
  const confirm = useConfirm();
  const [email, setEmail] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const need = useMissing(email.trim() === "" ? t("emailMissing") : undefined);
  // The address of the link just made, with the share it belongs to. It is
  // kept only here and only until that share is stopped or the panel closes.
  const [link, setLink] = useState<{ id: string; url: string } | null>(null);
  const [copied, setCopied] = useState(false);
  const shares = q.data ?? [];

  const withPerson = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(input.current)) return;
    const address = email.trim();
    const made = await act.run(() => api.createArtifactShare(artifact.id, { mode: "user", email: address }));
    if (made) {
      setEmail("");
      q.setData((prev) => [made, ...(prev ?? []).filter((x) => x.id !== made.id)]);
    }
  };
  const makeLink = async () => {
    const made = await act.run(() => api.createArtifactShare(artifact.id, { mode: "link" }));
    if (made) {
      const { url, ...rest } = made;
      setLink(url ? { id: made.id, url } : null);
      setCopied(false);
      q.setData((prev) => [rest, ...(prev ?? [])]);
    }
  };
  const stop = async (s: Share) => {
    const sure = await confirm(
      s.mode === "link"
        ? {
          title: t("confirmStopLink.title"),
          body: t("confirmStopLink.body"),
          action: t("confirmStopLink.action"),
          cancel: t("confirmStopLink.cancel"),
          danger: true,
        }
        : {
          title: t("confirmStopPerson.title", { name: s.shared_with?.name || s.shared_with?.email }),
          body: t("confirmStopPerson.body"),
          action: t("confirmStopPerson.action"),
          cancel: t("confirmStopPerson.cancel"),
          danger: true,
        },
    );
    if (!sure) return;
    const ok = await act.run(async () => {
      await api.deleteShare(s.id);
      return true;
    });
    if (ok) {
      q.setData((prev) => prev?.filter((x) => x.id !== s.id));
      if (link?.id === s.id) setLink(null);
    }
  };
  const copy = async () => {
    if (!link) return;
    try {
      await navigator.clipboard.writeText(link.url);
      setCopied(true);
    } catch {
      /* clipboard unavailable: the address stays on screen to copy by hand */
    }
  };

  return (
    <div className="share-controls">
      <p className="muted small">{t("intro")}</p>
      <form className="inline-form" noValidate onSubmit={(e) => void withPerson(e)}>
        <input
          ref={input}
          type="email"
          placeholder={t("emailPlaceholder")}
          aria-label={t("emailLabel")}
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
        />
        <button type="submit" className="btn btn-small" disabled={act.busy}>
          {t("sharePerson")}
        </button>
        <button type="button" className="btn btn-small" disabled={act.busy} onClick={() => void makeLink()}>
          {t("makeLink")}
        </button>
      </form>
      <MissingNote note={need.note} id={need.id} />
      {link && (
        <p className="inline-warning">
          {t("linkOnce")}{" "}
          <span className="mono">{link.url}</span>{" "}
          <button type="button" className="btn btn-small" onClick={() => void copy()}>
            {copied ? t("common:artifact.copied") : t("common:artifact.copy")}
          </button>
        </p>
      )}
      {act.error && <ErrorNote message={act.error} />}
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && shares.length === 0 && <p className="muted small">{t("notShared")}</p>}
      <ul className="rows">
        {shares.map((s) => (
          <li key={s.id} className="row memory-row">
            <div className="memory-main">
              <div>{s.mode === "link" ? t("aLink") : s.shared_with?.name || s.shared_with?.email}</div>
              <div className="muted small">
                <Chip>{s.mode === "link" ? t("anyoneWithLink") : t("onePerson")}</Chip> <RelTime ts={s.created_at} />
              </div>
            </div>
            <button type="button" className="btn btn-small btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void stop(s)}>
              {t("stop")}
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}

/**
 * Everything a project shares now, for its owner: also what can no longer be
 * reached from its artifact, so it can still be stopped.
 */
export function ProjectSharesSection({ projectId }: { projectId: string }) {
  const { t } = useTranslation(["sharing", "common"]);
  const q = useQuery(() => api.listProjectShares(projectId), [projectId]);
  const act = useAction();
  const confirm = useConfirm();
  const shares = q.data ?? [];
  const stop = async (s: Share) => {
    const sure = await confirm(
      s.mode === "link"
        ? {
          title: t("confirmStopLink.title"),
          body: t("confirmStopLink.body"),
          action: t("confirmStopLink.action"),
          cancel: t("confirmStopLink.cancel"),
          danger: true,
        }
        : {
          title: t("confirmStopPerson.title", { name: s.shared_with?.name || s.shared_with?.email }),
          body: t("confirmStopPerson.body"),
          action: t("confirmStopPerson.action"),
          cancel: t("confirmStopPerson.cancel"),
          danger: true,
        },
    );
    if (!sure) return;
    const ok = await act.run(async () => {
      await api.deleteShare(s.id);
      return true;
    });
    if (ok) q.setData((prev) => prev?.filter((x) => x.id !== s.id));
  };
  return (
    <section className="section anchor" id="shared">
      <h2>{t("project.title")}</h2>
      <p className="muted section-hint">{t("project.hint")}</p>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && shares.length === 0 && <Empty title={t("project.emptyTitle")} />}
      <ul className="rows">
        {shares.map((s) => (
          <li key={s.id} className="row memory-row">
            <div className="memory-main">
              <div className="mono">{s.name}</div>
              <div className="muted small">
                <Chip>{s.mode === "link" ? t("anyoneWithLink") : s.shared_with?.name || s.shared_with?.email}</Chip>{" "}
                {s.ticket_number != null && t("project.fromTicket", { number: s.ticket_number })} <RelTime ts={s.created_at} />
              </div>
            </div>
            <button type="button" className="btn btn-small btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void stop(s)}>
              {t("stop")}
            </button>
          </li>
        ))}
      </ul>
      {act.error && <ErrorNote message={act.error} />}
    </section>
  );
}

/** What other people have shared with the reader. */
export function SharedWithMePage() {
  const { t } = useTranslation(["sharing", "common"]);
  const q = useQuery(() => api.listSharedWithMe(), []);
  const shares = q.data ?? [];
  return (
    <div className="page page-narrow">
      <div className="page-head">
        <h1>{t("page.title")}</h1>
      </div>
      <p className="muted section-hint">{t("page.intro")}</p>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && shares.length === 0 && <Empty title={t("page.emptyTitle")}>{t("page.emptyBody")}</Empty>}
      <ul className="rows">
        {shares.map((s) => (
          <li key={s.id} className="row memory-row">
            <div className="memory-main">
              <div className="mono">{s.name}</div>
              <div className="muted small">
                {t("page.from", { name: s.shared_by, project: s.project_name })} <RelTime ts={s.created_at} />
              </div>
            </div>
            {s.media_type === "application/pdf" && (
              <a className="btn btn-small" href={shareFileUrl(s)} target="_blank" rel="noreferrer">
                {t("common:artifact.openInNewTab")}
              </a>
            )}
            <a className="btn btn-small" href={shareFileUrl(s)} download>
              {t("common:artifact.download")}
            </a>
          </li>
        ))}
      </ul>
    </div>
  );
}
