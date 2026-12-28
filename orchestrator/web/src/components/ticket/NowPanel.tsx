import type { TFunction } from "i18next";
import { Trans, useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import type { Artifact, Run, TicketDetail } from "../../api/types";
import type { Query } from "../../hooks/useQuery";
import { doing, runPath, taskPath } from "../../lib/tickets";
import { Money, Prose } from "../ui";
import { GatePanel } from "./GatePanel";
import { Files } from "./Records";
import { RunDuration } from "./RunsPanel";

type Props = {
  ticket: TicketDetail;
  artifacts: Query<Artifact[]>;
  busy: boolean;
  onReviewed: (next: TicketDetail) => void;
  onRetry: () => void;
  onChat: () => void;
};

// What a working ticket is waiting for when no agent is running. The review steps
// are the ones a schedule approves by itself.
const IDLE = ["intake", "planning", "in_progress", "story_review", "plan_review"] as const;
type Idle = (typeof IDLE)[number];
const isIdle = (s: string): s is Idle => (IDLE as readonly string[]).includes(s);

/**
 * The one thing the ticket needs right now, chosen by the phase the server
 * reports: a decision, the agents at work, a pause, a failure, or the outcome.
 */
export function NowPanel({ ticket: t, artifacts, busy, onReviewed, onRetry, onChat }: Props) {
  const { t: tr } = useTranslation(["tickets", "common"]);
  switch (t.phase) {
    case "review":
      return <GatePanel ticket={t} onReviewed={onReviewed} />;

    case "working":
      return (
        <section className="card now" aria-label={tr("now.label")}>
          <div className="now-head">
            <span className="now-flag now-flag-active">{tr("now.flag")}</span>
            <h2>
              {t.active_runs.length > 0
                ? tr("now.agentsWorking", { count: t.active_runs.length })
                : isIdle(t.status)
                  ? tr(`now.idle.${t.status}`)
                  : tr("now.nothingRunning")}
            </h2>
          </div>
          <ActiveRuns ticket={t} />
        </section>
      );

    case "paused":
      return (
        <section className="card now now-warning" aria-label={tr("now.paused.label")}>
          <div className="now-head">
            <span className="now-flag now-flag-warning">{tr("now.paused.flag")}</span>
            <h2>{tr("now.paused.title")}</h2>
          </div>
          {t.paused_reason && <Prose text={t.paused_reason} />}
          <p className="muted small">
            <Trans
              t={tr}
              i18nKey="now.paused.hint"
              components={{ goto: <Link to={`/projects/${t.project_id}#settings`} /> }}
            />
          </p>
          <ActiveRuns ticket={t} />
        </section>
      );

    case "failed": {
      const failed = t.failure?.tasks ?? [];
      const one = failed.length === 1 ? failed[0] : undefined;
      return (
        <section className="card now now-danger" aria-label={tr("now.failed.label")} role="alert">
          <div className="now-head">
            <span className="now-flag now-flag-danger">{tr("now.failed.flag")}</span>
            <h2>
              {one
                ? tr("now.failed.oneTask", { key: one.key, title: one.title })
                : failed.length > 1
                  ? tr("now.failed.tasks", { count: failed.length })
                  : tr("now.failed.ticket")}
            </h2>
          </div>
          {failed.length === 0 && (t.failure?.message || t.error) && <Prose text={t.failure?.message || t.error || ""} />}
          {failed.length > 0 && (
            <ul className="now-failures">
              {failed.map((f) => (
                <li key={f.key}>
                  {f.message && <Prose text={f.message} />}
                  <span className="now-links small">
                    <Link to={taskPath(t.id, f.key)}>
                      {one ? tr("now.failed.openTask", { key: f.key }) : tr("now.failed.openTaskTitled", { key: f.key, title: f.title })}
                    </Link>
                    {f.run_id && <Link to={`${taskPath(t.id, f.key)}?run=${f.run_id}`}>{tr("now.failed.lastRun")}</Link>}
                  </span>
                </li>
              ))}
            </ul>
          )}
          <div className="form-actions">
            {t.actions.retry && (
              <button type="button" className="btn btn-primary" disabled={busy} onClick={onRetry}>
                {tr("common:actions.retry")}
              </button>
            )}
            <button type="button" className="btn" onClick={onChat}>
              {tr("now.failed.chat")}
            </button>
          </div>
        </section>
      );
    }

    case "done":
      return (
        <section className="card now now-success" aria-label={tr("now.done.label")}>
          <div className="now-head">
            <span className="now-flag now-flag-success">{tr("now.done.flag")}</span>
            <h2>{tr("now.done.title")}</h2>
          </div>
          <p className="muted small">
            <Trans t={tr} i18nKey="now.done.totalCost" components={{ money: <Money value={t.cost_usd} /> }} />
          </p>
          <Files q={artifacts} compact />
        </section>
      );

    case "cancelled":
      return (
        <section className="card now" aria-label={tr("now.cancelled.label")}>
          <div className="now-head">
            <span className="now-flag">{tr("now.cancelled.flag")}</span>
            <h2>{tr("now.cancelled.title")}</h2>
          </div>
          <p className="muted small">{tr("now.cancelled.hint")}</p>
        </section>
      );
  }
}

function ActiveRuns({ ticket: t }: { ticket: TicketDetail }) {
  const { t: tr } = useTranslation("tickets");
  if (t.active_runs.length === 0) return null;
  return (
    <ul className="now-runs">
      {t.active_runs.map((r: Run) => {
        const task = t.tasks.find((k) => k.id === r.task_id);
        return (
          <li key={r.id}>
            <Link to={runPath(r)} className="now-run">
              <span className="now-run-what">
                {task ? (
                  <>
                    <span className="task-key">{task.key}</span> <strong>{task.title}</strong>
                  </>
                ) : (
                  <strong className="now-run-ticket">{doing(String(r.purpose))}</strong>
                )}
              </span>
              <span className="muted small">
                {runLine(tr, r.agent_slug, task ? doing(String(r.purpose)) : undefined, r.status === "queued")}
              </span>
              <span className="muted small now-run-time">
                <RunDuration run={r} />
              </span>
              <span className="now-run-go" aria-hidden="true">
                ›
              </span>
            </Link>
          </li>
        );
      })}
    </ul>
  );
}

/** "@dev", "@dev is implementing", with " (queued)" while the run waits to start. */
function runLine(t: TFunction<"tickets">, agent: string, what: string | undefined, queued: boolean): string {
  if (what === undefined) return queued ? t("now.run.queued", { agent }) : `@${agent}`;
  return queued ? t("now.run.doingQueued", { agent, doing: what }) : t("now.run.doing", { agent, doing: what });
}
