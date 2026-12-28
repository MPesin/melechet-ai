import { useEffect, useRef, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../api/client";
import type { Brief, Proposal } from "../api/types";
import { useAction, useMissing } from "../hooks/util";
import {
  BRIEF_ACCEPT,
  BRIEF_MAX_FILES,
  briefFileProblem,
  briefFiles,
  formatBytes,
  proposalStateLabel,
  proposalTone,
} from "../lib/briefs";
import { useProjectScope } from "./ProjectScope";
import { useConfirm } from "./Confirm";
import { ErrorNote, Field, InfoTip, Loading, MissingNote, Prose, RelTime, StatusBadge } from "./ui";
import { Icon } from "./icons";

// ---------- Writing a brief ----------

export type BriefDraft = { text: string; files: File[] };

export const emptyBriefDraft = (): BriefDraft => ({ text: "", files: [] });

export function briefDraftEmpty(d: BriefDraft): boolean {
  return d.text.trim() === "" && d.files.length === 0;
}

/** Sends a draft to the API: the files are read and sent as base64. */
export async function submitBrief(projectId: string, d: BriefDraft): Promise<Brief> {
  const files = await briefFiles(d.files);
  return api.createBrief(projectId, { body: d.text.trim(), files });
}

/** The text box and file picker for an idea or specification. */
export function BriefFields({
  draft,
  onChange,
  label,
  hint,
  autoFocus,
}: {
  draft: BriefDraft;
  onChange: (d: BriefDraft) => void;
  label?: string;
  hint?: string;
  autoFocus?: boolean;
}) {
  const { t } = useTranslation("projects");
  const picker = useRef<HTMLInputElement>(null);
  const [problem, setProblem] = useState<string>();

  const add = (list: FileList | null) => {
    if (!list) return;
    const next = [...draft.files];
    let msg: string | undefined;
    for (const f of Array.from(list)) {
      const bad = briefFileProblem(f);
      if (bad) msg = bad;
      else if (next.length >= BRIEF_MAX_FILES) msg = t("briefs.fields.tooManyFiles", { count: BRIEF_MAX_FILES });
      else if (!next.some((x) => x.name === f.name && x.size === f.size)) next.push(f);
    }
    setProblem(msg);
    onChange({ ...draft, files: next });
    if (picker.current) picker.current.value = "";
  };

  return (
    <div className="brief-fields">
      <Field label={label ?? t("briefs.fields.label")} hint={hint}>
        <textarea
          rows={6}
          autoFocus={autoFocus}
          value={draft.text}
          onChange={(e) => onChange({ ...draft, text: e.target.value })}
          placeholder={t("briefs.fields.placeholder")}
        />
      </Field>
      <div className="brief-files">
        <button type="button" className="btn btn-small" onClick={() => picker.current?.click()}>
          {t("briefs.fields.attach")}
        </button>
        <input
          ref={picker}
          type="file"
          multiple
          accept={BRIEF_ACCEPT}
          hidden
          onChange={(e) => add(e.target.files)}
        />
        {draft.files.map((f) => (
          <span key={f.name + f.size} className="chip brief-file">
            {f.name} <span className="muted">{formatBytes(f.size)}</span>
            <button
              type="button"
              className="chip-x"
              aria-label={t("briefs.fields.remove", { name: f.name })}
              onClick={() => onChange({ ...draft, files: draft.files.filter((x) => x !== f) })}
            >
              <Icon name="close" size={14} />
            </button>
          </span>
        ))}
        <span className="muted small">{t("briefs.fields.accepted")}</span>
      </div>
      {problem && <p className="inline-danger small">{problem}</p>}
    </div>
  );
}

// ---------- The section on the project page ----------

export function BriefsSection({ projectId }: { projectId: string }) {
  const { t } = useTranslation("projects");
  const scope = useProjectScope();
  const briefs = scope.briefs;
  const [adding, setAdding] = useState(false);

  return (
    <section className="section anchor" id="briefs">
      <div className="section-head">
        <h2>
          {t("briefs.section.title")}
          <InfoTip topic={t("briefs.section.title")}>{t("briefs.section.hint")}</InfoTip>
        </h2>
        {!adding && (
          <button type="button" className="btn btn-small" onClick={() => setAdding(true)}>
            {t("briefs.section.add")}
          </button>
        )}
      </div>
      {adding && <NewBrief projectId={projectId} onDone={() => setAdding(false)} />}
      {!briefs && <Loading />}
      {briefs && briefs.length === 0 && !adding && (
        <p className="muted section-hint">{t("briefs.section.empty")}</p>
      )}
      <div className="briefs">
        {briefs?.map((b) => <BriefCard key={b.id} brief={b} />)}
      </div>
    </section>
  );
}

function NewBrief({ projectId, onDone }: { projectId: string; onDone: () => void }) {
  const { t } = useTranslation(["projects", "common"]);
  const scope = useProjectScope();
  const act = useAction();
  const [draft, setDraft] = useState(emptyBriefDraft);
  const need = useMissing(briefDraftEmpty(draft) ? t("briefs.new.missing") : undefined);
  const form = useRef<HTMLFormElement>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(form.current?.querySelector("textarea"))) return;
    const b = await act.run(() => submitBrief(projectId, draft));
    if (b) {
      scope.setBrief(b);
      onDone();
    }
  };

  return (
    <form className="card form" ref={form} noValidate onSubmit={(e) => void submit(e)}>
      <BriefFields draft={draft} onChange={setDraft} label={t("briefs.new.label")} autoFocus />
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary" disabled={act.busy}>
          {act.busy ? t("briefs.new.sending") : t("briefs.new.propose")}
        </button>
        <button type="button" className="btn" onClick={onDone} disabled={act.busy}>
          {t("common:actions.cancel")}
        </button>
        <MissingNote note={need.note} id={need.id} />
      </div>
    </form>
  );
}

function BriefCard({ brief: b }: { brief: Brief }) {
  const { t } = useTranslation("projects");
  const scope = useProjectScope();
  const act = useAction();
  const confirm = useConfirm();

  const discard = async () => {
    const opened = b.proposals.some((p) => p.ticket_id);
    const sure = await confirm(
      opened
        ? {
          title: t("briefs.card.confirmDiscardOpened.title"),
          body: t("briefs.card.confirmDiscardOpened.body"),
          action: t("briefs.card.confirmDiscardOpened.action"),
          cancel: t("briefs.card.confirmDiscardOpened.cancel"),
          danger: true,
        }
        : {
          title: t("briefs.card.confirmDiscard.title"),
          body: t("briefs.card.confirmDiscard.body"),
          action: t("briefs.card.confirmDiscard.action"),
          cancel: t("briefs.card.confirmDiscard.cancel"),
          danger: true,
        },
    );
    if (!sure) return;
    const ok = await act.run(async () => {
      await api.deleteBrief(b.id);
      return true;
    });
    if (ok) scope.removeBrief(b.id);
  };

  return (
    <article
      className={`card brief anchor${b.status === "review" ? " gate" : ""}`}
      id={`brief-${b.id}`}
      aria-label={b.title}
    >
      <header className="brief-head">
        {b.status === "review" && <span className="gate-flag">{t("briefs.card.yourDecision")}</span>}
        <div className="brief-title-row">
          <h3>{b.title || t("briefs.card.untitled")}</h3>
          <BriefStatus brief={b} />
        </div>
        <p className="muted small">
          <Trans t={t} i18nKey="briefs.card.added" components={{ when: <RelTime ts={b.created_at} /> }} />
          {b.files.length > 0 && <> · {b.files.map((f) => f.name).join(", ")}</>}
        </p>
      </header>

      {b.status === "drafting" && (
        <p className="brief-working" role="status">
          <span className="spinner" aria-hidden="true" />
          {b.feedback
            ? t("briefs.card.revising")
            : t("briefs.card.reading")}
        </p>
      )}
      {b.status === "failed" && <FailedBrief brief={b} />}
      {b.summary && b.status !== "drafting" && <Prose text={b.summary} />}
      {b.status === "review" && <ReviewBrief brief={b} />}
      {b.status === "approved" && <Backlog brief={b} />}

      <BriefSource brief={b} />
      {act.error && <ErrorNote message={act.error} />}
      <div className="brief-foot">
        <button type="button" className="btn btn-small btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void discard()}>
          {t("briefs.card.discard")}
        </button>
      </div>
    </article>
  );
}

function BriefStatus({ brief: b }: { brief: Brief }) {
  const { t } = useTranslation("projects");
  switch (b.status) {
    case "drafting":
      return <StatusBadge status="planning" label={t("briefs.status.drafting")} />;
    case "review":
      return <StatusBadge status="plan_review" label={t("briefs.status.review")} />;
    case "failed":
      return <StatusBadge status="failed" />;
    default:
      return (
        <StatusBadge
          status={b.progress.done === b.progress.total ? "done" : "in_progress"}
          label={t("briefs.status.progress", { done: b.progress.done, total: b.progress.total })}
        />
      );
  }
}

function BriefSource({ brief: b }: { brief: Brief }) {
  const { t } = useTranslation("projects");
  if (!b.body) return null;
  return (
    <details className="brief-source">
      <summary className="small">{t("briefs.source")}</summary>
      <Prose text={b.body} className="small" />
    </details>
  );
}

function FailedBrief({ brief: b }: { brief: Brief }) {
  const { t } = useTranslation("projects");
  const scope = useProjectScope();
  const act = useAction();
  return (
    <div className="brief-failed">
      <ErrorNote message={b.error || t("briefs.failed.error")} />
      <div className="form-actions">
        <button
          type="button"
          className="btn btn-primary"
          disabled={act.busy}
          onClick={() => void act.run(() => api.retryBrief(b.id)).then((n) => n && scope.setBrief(n))}
        >
          {act.busy ? t("briefs.failed.retrying") : t("briefs.failed.tryAgain")}
        </button>
      </div>
      {act.error && <ErrorNote message={act.error} />}
    </div>
  );
}

// ---------- Review ----------

function ReviewBrief({ brief: b }: { brief: Brief }) {
  const { t } = useTranslation(["projects", "common"]);
  const scope = useProjectScope();
  const act = useAction();
  const [commenting, setCommenting] = useState(false);
  const [feedback, setFeedback] = useState("");
  const comment = useRef<HTMLTextAreaElement>(null);
  const need = useMissing(feedback.trim() === "" ? t("briefs.review.commentMissing") : undefined);
  const kept = b.proposals.filter((p) => p.state !== "dropped").length;
  const approveNeed = useMissing(kept === 0 ? t("briefs.review.approveNone") : undefined);

  useEffect(() => {
    setCommenting(false);
    setFeedback("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [b.id, b.updated_at]);

  const send = async (approve: boolean) => {
    if (approve ? !approveNeed.check() : !need.check(comment.current)) return;
    const next = await act.run(() =>
      api.reviewBrief(b.id, approve ? { approve: true } : { approve: false, feedback: feedback.trim() }),
    );
    if (next) scope.setBrief(next);
  };

  return (
    <div className="brief-review">
      <p className="muted">{t("briefs.review.intro")}</p>
      {b.questions.length > 0 && (
        <div className="brief-notes">
          <h4>{t("briefs.review.questions")}</h4>
          <ul>
            {b.questions.map((q) => (
              <li key={q}>{q}</li>
            ))}
          </ul>
          <p className="muted small">{t("briefs.review.questionsHint")}</p>
        </div>
      )}
      <ProposalList brief={b} />
      {b.uncovered.length > 0 && (
        <div className="brief-notes">
          <h4>{t("briefs.review.uncovered")}</h4>
          <ul>
            {b.uncovered.map((u) => (
              <li key={u}>{u}</li>
            ))}
          </ul>
        </div>
      )}
      {act.error && <ErrorNote message={act.error} />}
      {commenting ? (
        <div className="gate-reject">
          <Field label={t("briefs.review.commentLabel")} hint={t("briefs.review.commentHint")}>
            <textarea
              ref={comment}
              rows={3}
              autoFocus
              value={feedback}
              onChange={(e) => setFeedback(e.target.value)}
              placeholder={t("briefs.review.commentPlaceholder")}
            />
          </Field>
          <div className="form-actions">
            <button
              type="button"
              className="btn btn-primary"
              disabled={act.busy}
              onClick={() => void send(false)}
            >
              {act.busy ? t("briefs.review.sending") : t("briefs.review.sendBack")}
            </button>
            <button type="button" className="btn" disabled={act.busy} onClick={() => {
                setCommenting(false);
                need.reset();
              }}>
              {t("common:actions.cancel")}
            </button>
            <MissingNote note={need.note} id={need.id} />
          </div>
        </div>
      ) : (
        <div className="form-actions">
          <button type="button" className="btn btn-primary" disabled={act.busy} onClick={() => void send(true)}>
            {act.busy ? t("briefs.review.sending") : t("briefs.review.approve", { count: kept })}
          </button>
          <button type="button" className="btn" disabled={act.busy} onClick={() => setCommenting(true)}>
            {t("briefs.review.comment")}
          </button>
          <MissingNote note={approveNeed.note} id={approveNeed.id} />
        </div>
      )}
    </div>
  );
}

// ---------- The list of proposals (review and backlog) ----------

function ProposalList({ brief: b }: { brief: Brief }) {
  const { t } = useTranslation("projects");
  const scope = useProjectScope();
  const act = useAction();
  const [adding, setAdding] = useState(false);
  const reviewing = b.status === "review";

  const move = async (key: string, by: -1 | 1) => {
    const keys = b.proposals.map((p) => p.key);
    const i = keys.indexOf(key);
    const j = i + by;
    if (j < 0 || j >= keys.length) return;
    [keys[i], keys[j]] = [keys[j], keys[i]];
    const next = await act.run(() => api.updateBrief(b.id, { order: keys }));
    if (next) scope.setBrief(next);
  };

  return (
    <>
      <ol className="rows proposals">
        {b.proposals.map((p, i) => (
          <ProposalRow
            key={p.id}
            brief={b}
            proposal={p}
            canUp={reviewing && i > 0}
            canDown={reviewing && i < b.proposals.length - 1}
            onMove={(by) => void move(p.key, by)}
            busy={act.busy}
          />
        ))}
      </ol>
      {act.error && <ErrorNote message={act.error} />}
      {adding ? (
        <ProposalEditor brief={b} onDone={() => setAdding(false)} />
      ) : (
        <div>
          <button type="button" className="btn btn-small btn-ghost" onClick={() => setAdding(true)}>
            {t("briefs.proposals.addTicket")}
          </button>
        </div>
      )}
    </>
  );
}

function ProposalRow({
  brief: b,
  proposal: p,
  canUp,
  canDown,
  onMove,
  busy,
}: {
  brief: Brief;
  proposal: Proposal;
  canUp: boolean;
  canDown: boolean;
  onMove: (by: -1 | 1) => void;
  busy: boolean;
}) {
  const scope = useProjectScope();
  const act = useAction();
  const { t } = useTranslation(["projects", "common"]);
  const [editing, setEditing] = useState(false);
  const reviewing = b.status === "review";
  const dropped = p.state === "dropped";

  const setDropped = async (drop: boolean) => {
    const next = await act.run(() => api.updateProposal(p.id, { dropped: drop }));
    if (next) scope.setBrief(next);
  };
  const start = async () => {
    const ticket = await act.run(() => api.startProposal(p.id));
    if (ticket) scope.addTicket(ticket);
  };

  if (editing) {
    return (
      <li className="row proposal">
        <ProposalEditor brief={b} proposal={p} onDone={() => setEditing(false)} />
      </li>
    );
  }

  return (
    <li className={`row proposal${dropped ? " proposal-dropped" : ""}`}>
      {reviewing && (
        <span className="proposal-order">
          <button type="button" className="btn btn-small btn-ghost" disabled={!canUp || busy} onClick={() => onMove(-1)} aria-label={t("briefs.proposals.moveUp", { key: p.key })}>
            ↑
          </button>
          <button type="button" className="btn btn-small btn-ghost" disabled={!canDown || busy} onClick={() => onMove(1)} aria-label={t("briefs.proposals.moveDown", { key: p.key })}>
            ↓
          </button>
        </span>
      )}
      <span className="proposal-key num">{p.ticket_number ? `#${p.ticket_number}` : p.key}</span>
      <div className="proposal-main">
        <div className="proposal-title">
          {p.ticket_id ? <Link to={`/tickets/${p.ticket_id}`}>{p.title}</Link> : p.title}
        </div>
        <div className="muted small proposal-meta">
          {p.ticket_number && <span>{p.key}</span>}
          {p.after.length > 0 && <span>{t("briefs.proposals.after", { keys: p.after.join(", ") })}</span>}
          {p.source && <span>{t("briefs.proposals.from", { source: p.source })}</span>}
        </div>
        <details className="proposal-request">
          <summary className="small">{t("briefs.proposals.request")}</summary>
          <Prose text={p.request} className="small" />
        </details>
        {act.error && <ErrorNote message={act.error} />}
      </div>
      <div className="proposal-side">
        {!reviewing && <StatusBadge status={proposalTone(p)} label={proposalStateLabel(p)} />}
        <div className="proposal-actions">
          {!reviewing && (p.state === "next" || p.state === "waiting") && (
            <button type="button" className="btn btn-small" disabled={act.busy} onClick={() => void start()}>
              {t("briefs.proposals.startNow")}
            </button>
          )}
          {p.editable && !dropped && (
            <button type="button" className="btn btn-small btn-ghost" disabled={act.busy} onClick={() => setEditing(true)}>
              {t("common:actions.edit")}
            </button>
          )}
          {p.editable &&
            (dropped ? (
              <button type="button" className="btn btn-small btn-ghost" disabled={act.busy} onClick={() => void setDropped(false)}>
                {t("briefs.proposals.restore")}
              </button>
            ) : (
              <button type="button" className="btn btn-small btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void setDropped(true)}>
                {t("briefs.proposals.drop")}
              </button>
            ))}
        </div>
      </div>
    </li>
  );
}

/** Edit one proposal, or write a new one when `proposal` is not given. */
function ProposalEditor({ brief: b, proposal: p, onDone }: { brief: Brief; proposal?: Proposal; onDone: () => void }) {
  const scope = useProjectScope();
  const act = useAction();
  const { t } = useTranslation(["projects", "common"]);
  const [title, setTitle] = useState(p?.title ?? "");
  const [request, setRequest] = useState(p?.request ?? "");
  const [after, setAfter] = useState<string[]>(p?.after ?? []);
  const others = b.proposals.filter((o) => o.key !== p?.key && o.state !== "dropped");
  const need = useMissing(title.trim() === "" || request.trim() === "" ? t("briefs.editor.missing") : undefined);
  const titleInput = useRef<HTMLInputElement>(null);
  const requestInput = useRef<HTMLTextAreaElement>(null);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(title.trim() === "" ? titleInput.current : requestInput.current)) return;
    const body = { title: title.trim(), request: request.trim(), after };
    const next = await act.run(() => (p ? api.updateProposal(p.id, body) : api.addProposal(b.id, body)));
    if (next) {
      scope.setBrief(next);
      onDone();
    }
  };

  return (
    <form className="form proposal-editor" onSubmit={(e) => void save(e)}>
      <Field label={t("briefs.editor.title")}>
        <input ref={titleInput} value={title} onChange={(e) => setTitle(e.target.value)} maxLength={80} autoFocus />
      </Field>
      <Field label={t("briefs.editor.request")} hint={t("briefs.editor.requestHint")}>
        <textarea ref={requestInput} rows={5} value={request} onChange={(e) => setRequest(e.target.value)} />
      </Field>
      {others.length > 0 && (
        <fieldset className="proposal-after">
          <legend className="field-label">{t("briefs.editor.comesAfter")}</legend>
          {others.map((o) => (
            <label key={o.key} className="check-line">
              <input
                type="checkbox"
                checked={after.includes(o.key)}
                onChange={(e) => setAfter((cur) => (e.target.checked ? [...cur, o.key] : cur.filter((k) => k !== o.key)))}
              />
              <span>
                <span className="num">{o.key}</span> {o.title}
              </span>
            </label>
          ))}
        </fieldset>
      )}
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary btn-small" disabled={act.busy}>
          {act.busy ? t("common:actions.saving") : p ? t("common:actions.save") : t("briefs.editor.addTicket")}
        </button>
        <button type="button" className="btn btn-small" onClick={onDone} disabled={act.busy}>
          {t("common:actions.cancel")}
        </button>
        <MissingNote note={need.note} id={need.id} />
      </div>
    </form>
  );
}

// ---------- After approval ----------

function Backlog({ brief: b }: { brief: Brief }) {
  const { t } = useTranslation("projects");
  const scope = useProjectScope();
  const act = useAction();

  const setMax = async (n: number) => {
    const next = await act.run(() => api.updateBrief(b.id, { max_open: n }));
    if (next) scope.setBrief(next);
  };

  return (
    <div className="brief-backlog">
      <ProposalList brief={b} />
      <div className="brief-settings small">
        <label>
          {t("briefs.backlog.openAtATime")}{" "}
          <select value={b.max_open} disabled={act.busy} onChange={(e) => void setMax(Number(e.target.value))}>
            {Array.from({ length: Math.max(5, b.max_open) }, (_, i) => i + 1).map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </label>
        <span className="muted">{t("briefs.backlog.hint")}</span>
      </div>
      {act.error && <ErrorNote message={act.error} />}
    </div>
  );
}
