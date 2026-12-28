import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import type { Artifact, Decision, Run, Task, TicketDetail } from "../../api/types";
import type { Query } from "../../hooks/useQuery";
import { capitalize } from "../../lib/format";
import { doing, taskFact, taskPath } from "../../lib/tickets";
import { Chip, Empty, ErrorNote, Loading, Money, Prose, StatusBadge } from "../ui";
import { TaskWaits } from "./GatePanel";
import { Artifacts, Decisions, Files } from "./Records";
import { RunDetail, RunDuration } from "./RunsPanel";
import type { RunEventSource } from "./Transcript";
import { Icon } from "../icons";

type Props = {
  ticket: TicketDetail;
  task: Task;
  projectName: string | undefined;
  runs: Query<Run[]>;
  decisions: Query<Decision[]>;
  artifacts: Query<Artifact[]>;
  /** The run named in the URL, if any. */
  selectedRun: string | undefined;
  onSelectRun: (id: string | undefined) => void;
  onRunChanged: (run: Run) => void;
  subscribe: RunEventSource;
  reconnects: number;
  onChat: () => void;
};

/**
 * Everything about one task on its own page: where it stands, each agent run
 * in order with its transcript, and the files, decisions and documents it
 * produced.
 */
export function TaskView(props: Props) {
  const { t: tr } = useTranslation(["tickets", "common"]);
  const { ticket: t, task, projectName, runs, decisions, artifacts } = props;
  const index = t.tasks.findIndex((k) => k.id === task.id);
  const prev = index > 0 ? t.tasks[index - 1] : undefined;
  const next = index >= 0 && index < t.tasks.length - 1 ? t.tasks[index + 1] : undefined;
  const own = (runs.data ?? [])
    .filter((r) => r.task_id === task.id)
    .sort((a, b) => a.created_at.localeCompare(b.created_at));
  const hasFiles = (artifacts.data ?? []).some((a) => a.kind === "file" && a.task_key === task.key);

  return (
    <div className="page ticket-page task-page">
      <div className="task-nav">
        <nav className="crumbs" aria-label={tr("common:nav.breadcrumb")}>
          <Link to="/">{tr("common:nav.projects")}</Link>
          <span aria-hidden="true">/</span>
          <Link to={`/projects/${t.project_id}`}>{projectName ?? tr("crumbs.project")}</Link>
          <span aria-hidden="true">/</span>
          <Link to={`/tickets/${t.id}`}>
            #{t.number} {t.title || tr("crumbs.untitledTicket")}
          </Link>
          <span aria-hidden="true">/</span>
          <span>{task.key}</span>
        </nav>
        <nav className="task-siblings small" aria-label={tr("crumbs.otherTasks")}>
          {prev && (
            <Link to={taskPath(t.id, prev.key)} title={prev.title}>
              <Icon name="arrowLeft" size={14} /> {prev.key}
            </Link>
          )}
          {next && (
            <Link to={taskPath(t.id, next.key)} title={next.title}>
              {next.key} <Icon name="arrowRight" size={14} />
            </Link>
          )}
        </nav>
      </div>

      <header className="ticket-head">
        <div className="ticket-head-main">
          <h1>
            <span className="ticket-num">{task.key}</span> {task.title}
          </h1>
          <div className="ticket-head-meta">
            <StatusBadge status={task.status} />
            <Chip title={tr("task.agent")}>@{task.agent_slug}</Chip>
            <Chip title={tr("task.modelTier")}>{task.model ?? task.model_tier}</Chip>
            {task.skill && <Chip title={tr("task.skill")}>{task.skill}</Chip>}
            <span>
              <Money value={task.cost_usd} />
            </span>
            {task.review_rounds > 0 && (
              <span className="muted small">
                {tr("task.sentBack", { count: task.review_rounds })}
              </span>
            )}
          </div>
          <TaskLinks ticket={t} task={task} />
        </div>
        <div className="ticket-head-actions">
          <button type="button" className="btn" onClick={props.onChat}>
            {tr("task.chatAbout", { key: task.key })}
          </button>
        </div>
      </header>

      {task.error && (
        <div className="note note-danger" role="alert">
          <span className="note-text">
            <strong>{tr("task.failed")}</strong> {task.error}
          </span>
        </div>
      )}

      {task.result_summary && (
        <section className="card task-result-card">
          <h2 className="panel-title">{tr("task.result")}</h2>
          <Prose text={task.result_summary} />
        </section>
      )}

      <section className="panel">
        <h2 className="panel-title">{tr("task.activity")}</h2>
        {runs.loading && <Loading />}
        {runs.error && <ErrorNote message={runs.error} onRetry={() => void runs.refetch()} />}
        {runs.data && own.length === 0 && (
          <Empty title={tr("task.noRuns")}>{tr("task.noRunsHint", { fact: taskFact(task, t.id) })}</Empty>
        )}
        {own.length > 0 && <TaskRuns {...props} runs={own} key={task.id} />}
      </section>

      {hasFiles && (
        <section className="panel">
          <h2 className="panel-title">{tr("task.files")}</h2>
          <Files q={artifacts} taskKey={task.key} compact />
        </section>
      )}
      <Records title={tr("task.decisions")}>
        <Decisions q={decisions} taskKey={task.key} hideEmpty />
      </Records>
      <Records title={tr("task.handoffsAndReviews")}>
        <Artifacts q={artifacts} taskKey={task.key} hideEmpty />
      </Records>

      {(task.description || task.acceptance) && (
        <details className="card disclosure fold brief-fold" open={own.length === 0}>
          <summary>
            <h2>{tr("task.brief")}</h2>
            <span className="muted small">{tr("task.briefSummary")}</span>
          </summary>
          {task.description && <Prose text={task.description} />}
          {task.acceptance && (
            <>
              <h4>{tr("task.acceptance")}</h4>
              <Prose text={task.acceptance} />
            </>
          )}
        </details>
      )}
    </div>
  );
}

/** A titled section that disappears along with its content. */
function Records({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="panel panel-optional">
      <h2 className="panel-title">{title}</h2>
      {children}
    </section>
  );
}

/** What the task comes after and what still holds it back, as links. */
function TaskLinks({ ticket: t, task }: { ticket: TicketDetail; task: Task }) {
  const { t: tr } = useTranslation("tickets");
  if (task.depends_on.length === 0 && task.waits_for.length === 0) return null;
  return (
    <div className="task-links muted small">
      {task.depends_on.length > 0 && (
        <span>
          {tr("task.after")}{" "}
          {task.depends_on.map((key, i) => {
            const dep = t.tasks.find((k) => k.key === key);
            return (
              <span key={key}>
                {i > 0 && ", "}
                {dep ? (
                  <Link to={taskPath(t.id, key)} title={dep.title}>
                    {key}
                  </Link>
                ) : (
                  key
                )}
                {dep && ` (${tr(`taskStatus.${dep.status}`)})`}
              </span>
            );
          })}
        </span>
      )}
      <TaskWaits task={task} />
    </div>
  );
}

/**
 * The task's runs, oldest first. One is open at a time: the one in the URL,
 * otherwise the one in flight, otherwise the latest.
 */
function TaskRuns({
  runs,
  selectedRun,
  onSelectRun,
  onRunChanged,
  subscribe,
  reconnects,
}: Omit<Props, "runs"> & { runs: Run[] }) {
  const [closed, setClosed] = useState(false);
  const live = runs.find((r) => r.status === "running" || r.status === "queued");
  const fallback = closed ? undefined : (live ?? runs[runs.length - 1])?.id;
  const openId = runs.some((r) => r.id === selectedRun) ? selectedRun : fallback;

  const toggle = (id: string) => {
    if (id === openId) {
      setClosed(true);
      onSelectRun(undefined);
    } else {
      setClosed(false);
      onSelectRun(id);
    }
  };

  return (
    <ol className="task-runs">
      {runs.map((r) => {
        const open = r.id === openId;
        return (
          <li key={r.id} className={`card task-run${open ? " task-run-open" : ""}`}>
            <button type="button" className="run-row task-run-row" aria-expanded={open} onClick={() => toggle(r.id)}>
              <span className="run-row-main">
                <span className="run-agent">{capitalize(doing(String(r.purpose)))}</span>
                <span className="muted">@{r.agent_slug}</span>
              </span>
              <StatusBadge status={r.status} />
              <span className="run-row-meta muted small">
                <Money value={r.cost_usd} />
                <RunDuration run={r} />
              </span>
            </button>
            {open && <RunDetail run={r} onRunChanged={onRunChanged} subscribe={subscribe} reconnects={reconnects} />}
          </li>
        );
      })}
    </ol>
  );
}
