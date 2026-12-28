import { Fragment, type ReactNode, type RefObject, useId, useLayoutEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { useDismiss, useNow } from "../hooks/util";
import { markdown } from "../lib/markdown";
import { formatBudget, formatDateTime, formatPercent, formatRelative, formatUSD } from "../lib/format";
import type { Tone } from "../lib/schedules";
import { statusLabel } from "../lib/tickets";
import { Icon, type IconName } from "./icons";

// ---------- Status badges ----------

/** One colour language for ticket, task, run and agent states. */
const TONES: Record<string, Tone> = {
  // waiting / inactive
  pending: "neutral",
  queued: "neutral",
  ready: "neutral",
  cancelled: "neutral",
  retired: "neutral",
  provisioning: "neutral",
  // agents are working
  intake: "active",
  planning: "active",
  in_progress: "active",
  implementing: "active",
  reviewing: "active",
  security_review: "active",
  integrating: "active",
  running: "active",
  // the user is needed
  story_review: "attention",
  agent_review: "attention",
  plan_review: "attention",
  acceptance: "attention",
  paused: "warning",
  // outcomes
  done: "success",
  succeeded: "success",
  production: "success",
  failed: "danger",
  stuck: "warning",
  testing: "warning",
  review: "warning",
};

export function statusTone(status: string): Tone {
  return TONES[status] ?? "neutral";
}

export function StatusBadge({ status, label }: { status: string; label?: string }) {
  useTranslation(); // re-render when the language changes
  return (
    <span className={`badge badge-${statusTone(status)}`}>
      <span className="badge-dot" aria-hidden="true" />
      {label ?? statusLabel(status)}
    </span>
  );
}

/** A badge whose tone and words the caller already knows. */
export function Badge({ tone, label }: { tone: Tone; label: string }) {
  return (
    <span className={`badge badge-${tone}`}>
      <span className="badge-dot" aria-hidden="true" />
      {label}
    </span>
  );
}

/** Marks a ticket that a schedule created. Says "scheduled" to screen readers. */
export function RepeatMark() {
  const { t } = useTranslation();
  return (
    <span className="repeat-mark">
      <Icon name="repeat" size={13} />
      <span className="sr-only">{t("repeatMark.scheduled")} </span>
    </span>
  );
}

const MARK_ICON: Partial<Record<Tone, IconName>> = { success: "check", danger: "alert" };

/**
 * Compact status indicator for tight lists. Purely decorative: the shape
 * differs per tone, and callers put the status in words next to it (visible
 * or screen-reader only).
 */
export function StatusMark({ status }: { status: string }) {
  const tone = statusTone(status);
  const mark = MARK_ICON[tone];
  return (
    <span className={`status-mark status-mark-${tone}`} aria-hidden="true">
      {mark && <Icon name={mark} size={12} />}
    </span>
  );
}

export function Chip({ children, title }: { children: ReactNode; title?: string }) {
  return (
    <span className="chip" title={title}>
      {children}
    </span>
  );
}

// ---------- Loading / error / empty ----------

export function Loading({ label }: { label?: string }) {
  const { t } = useTranslation();
  return (
    <div className="state state-loading" role="status">
      <span className="spinner" aria-hidden="true" />
      {label ?? t("actions.loading")}
    </div>
  );
}

export function ErrorNote({ message, onRetry }: { message: string; onRetry?: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="note note-danger" role="alert">
      <span className="note-text">{message}</span>
      {onRetry && (
        <button type="button" className="btn btn-small" onClick={onRetry}>
          {t("actions.tryAgain")}
        </button>
      )}
    </div>
  );
}

export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="state state-empty">
      <p className="state-title">{title}</p>
      {children && <p className="state-hint">{children}</p>}
    </div>
  );
}

// ---------- Small formatters ----------

export function RelTime({ ts }: { ts: string }) {
  const now = useNow();
  return (
    <time dateTime={ts} title={formatDateTime(ts)}>
      {formatRelative(ts, now)}
    </time>
  );
}

export function Money({ value }: { value: number | undefined }) {
  return <span className="num">{formatUSD(value)}</span>;
}

/** Spend against a hard budget. A budget of 0 is treated as "no budget set". */
export function BudgetBar({ spent, budget }: { spent: number; budget: number }) {
  const { t } = useTranslation();
  const parts = { num: <span className="num" />, muted: <span className="muted" /> };
  if (!(budget > 0)) {
    return (
      <div className="budget">
        <div className="budget-text">
          <Trans i18nKey="budget.spentNoBudget" values={{ spent: formatUSD(spent) }} components={parts} />
        </div>
      </div>
    );
  }
  const ratio = spent / budget;
  const level = ratio >= 1 ? "danger" : ratio >= 0.8 ? "warning" : "ok";
  return (
    <div className="budget">
      <div
        className={`meter meter-${level}`}
        role="progressbar"
        aria-label={t("budget.used")}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.min(100, Math.round(ratio * 100))}
      >
        <span style={{ width: `${Math.min(100, Math.max(ratio > 0 ? 2 : 0, ratio * 100))}%` }} />
      </div>
      <div className="budget-text">
        <Trans
          i18nKey="budget.spentOf"
          values={{ spent: formatUSD(spent), budget: formatBudget(budget) }}
          components={parts}
        />
        {level === "danger" && <span className="budget-flag danger"> · {t("budget.reached")}</span>}
        {level === "warning" && (
          <span className="budget-flag warning"> · {t("budget.percentUsed", { percent: formatPercent(ratio) })}</span>
        )}
      </div>
    </div>
  );
}

/** Text rendered as Markdown, keeping single line breaks. Never interprets HTML. */
/** Markdown text; headingIds gives its headings ids, for links to its sections. */
export function Prose({ text, className, headingIds }: { text: string; className?: string; headingIds?: boolean }) {
  return <div className={`prose${className ? " " + className : ""}`}>{markdown(text, undefined, headingIds)}</div>;
}

const TIP_WIDTH = 280;
const TIP_MARGIN = 12;

/**
 * Where a tip (280px, or the screen less its margins) starts, relative to the
 * element it hangs from, so that it stays on screen whatever side of the
 * screen that element is on. Measured when it opens.
 */
export function useTipOffset(anchor: RefObject<HTMLElement | null>, open: boolean): number {
  const [offset, setOffset] = useState(0);
  useLayoutEffect(() => {
    if (!open || !anchor.current) return;
    const left = anchor.current.getBoundingClientRect().left;
    const screen = document.documentElement.clientWidth;
    const width = Math.min(TIP_WIDTH, screen - 2 * TIP_MARGIN);
    const start = Math.max(TIP_MARGIN, Math.min(left, screen - TIP_MARGIN - width));
    setOffset(start - left);
  }, [anchor, open]);
  return offset;
}

/**
 * A "?" beside a heading that opens the explanation of a section, so the page
 * keeps to its data and actions. Opens on click or tap; Escape or a click
 * elsewhere closes it. `topic` names the section for screen readers.
 */
export function InfoTip({ topic, children }: { topic: string; children: ReactNode }) {
  const { t } = useTranslation();
  const id = useId();
  const box = useRef<HTMLSpanElement>(null);
  const [open, setOpen] = useState(false);
  const offset = useTipOffset(box, open);
  useDismiss(box, open, () => setOpen(false));
  return (
    <span className="info-tip" ref={box}>
      <button
        type="button"
        className="info-tip-btn"
        aria-label={t("infoTip.label", { topic })}
        aria-expanded={open}
        aria-controls={id}
        aria-describedby={id}
        onClick={() => setOpen((v) => !v)}
      >
        ?
      </button>
      <span id={id} role="note" className="tile-tip info-tip-pop" style={{ left: offset }} hidden={!open}>
        {children}
      </span>
    </span>
  );
}

/**
 * Why a form cannot be sent yet (see useMissing): beside its button, or with
 * `field` on a line of its own under the field it is about. `id` is the
 * hook's, so the field is described by this note.
 */
export function MissingNote({ note, id, field = false }: { note?: string; id?: string; field?: boolean }) {
  return (
    <span className={field ? "form-missing form-missing-field" : "form-missing"} role="status" id={note ? id : undefined}>
      {note && (
        <>
          <Icon name="alert" size={14} className="form-missing-mark" />
          {note}
        </>
      )}
    </span>
  );
}

/** A file path that wraps after a "/" rather than inside a name. */
export function PathText({ path }: { path: string }) {
  const parts = path.split("/");
  return (
    <>
      {parts.map((p, i) => (
        <Fragment key={i}>
          {p}
          {i < parts.length - 1 && (
            <>
              /<wbr />
            </>
          )}
        </Fragment>
      ))}
    </>
  );
}

export function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  );
}
