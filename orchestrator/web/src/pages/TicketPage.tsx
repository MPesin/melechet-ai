import { useCallback, useEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link, Navigate, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { api } from "../api/client";
import type { Run, RunEvent, TicketDetail } from "../api/types";
import { useDeclareProject, useProjectScope } from "../components/ProjectScope";
import { AgentName } from "../components/ScheduleBits";
import { StoryView } from "../components/ticket/GatePanel";
import { NowPanel } from "../components/ticket/NowPanel";
import { Artifacts, Decisions, Files } from "../components/ticket/Records";
import { RunsPanel } from "../components/ticket/RunsPanel";
import { Stepper } from "../components/ticket/Stepper";
import { TaskProgress, TaskRows } from "../components/ticket/TaskRows";
import { TaskView } from "../components/ticket/TaskView";
import type { RunEventSource } from "../components/ticket/Transcript";
import { useConfirm } from "../components/Confirm";
import { Empty, ErrorNote, Loading, Money, Prose, RelTime, StatusBadge } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useAction, useDebounced, useDismiss } from "../hooks/util";
import { runPath, ticketStateKey } from "../lib/tickets";
import { Icon } from "../components/icons";

type Resource = "ticket" | "runs" | "records";

type View = { kind: "overview" } | { kind: "history" } | { kind: "task"; key: string } | { kind: "unknown" };

/** Which of the ticket's pages the rest of the URL names. */
function parseView(rest: string): View {
  const parts = rest.split("/").filter(Boolean);
  if (parts.length === 0) return { kind: "overview" };
  if (parts.length === 1 && parts[0] === "history") return { kind: "history" };
  if (parts.length === 2 && parts[0] === "tasks") return { kind: "task", key: decodeURIComponent(parts[1]!) };
  return { kind: "unknown" };
}

/**
 * A ticket: its overview, its history, and a page per task. The three share
 * one load of the ticket and one live stream, so moving between them is instant.
 */
export function TicketPage() {
  const { t: tr } = useTranslation(["tickets", "common"]);
  const params = useParams();
  const id = params.id ?? "";
  const view = parseView(params["*"] ?? "");
  const [search, setSearch] = useSearchParams();
  const navigate = useNavigate();
  const selectedRun = search.get("run") ?? undefined;
  const legacyTab = search.get("tab");

  const selectRun = useCallback(
    (runId: string | undefined) => {
      setSearch((prev) => {
        const next = new URLSearchParams(prev);
        if (runId === undefined) next.delete("run");
        else next.set("run", runId);
        return next;
      });
    },
    [setSearch],
  );

  const ticket = useQuery(() => api.getTicket(id), [id]);
  const runs = useQuery(() => api.listRuns(id), [id]);
  const decisions = useQuery(() => api.listDecisions(id), [id]);
  const artifacts = useQuery(() => api.listArtifacts(id), [id]);

  // Tell the layout where we are so it shows this ticket's project sidebar.
  // (While switching tickets, `ticket.data` is briefly the previous one.)
  const current = ticket.data?.id === id ? ticket.data : undefined;
  useDeclareProject(current?.project_id, id);
  const scope = useProjectScope();
  const projectName = scope.projectId === current?.project_id ? scope.project?.name : undefined;

  // The sidebar's list follows the project stream; nudge it when this page
  // already knows the ticket moved on (e.g. right after a gate decision).
  const listed = scope.tickets?.find((x) => x.id === current?.id);
  const listStale =
    current !== undefined &&
    listed !== undefined &&
    (listed.status !== current.status || listed.title !== current.title || listed.phase !== current.phase);
  const refreshScope = scope.refresh;
  useEffect(() => {
    if (listStale) refreshScope();
  }, [listStale, current?.status, current?.title, current?.phase, refreshScope]);

  // --- Live updates: collect what changed, refetch once things settle ---
  const pending = useRef(new Set<Resource>());
  const flush = useDebounced(() => {
    const what = pending.current;
    pending.current = new Set();
    if (what.has("ticket")) void ticket.refetch();
    if (what.has("runs")) void runs.refetch();
    if (what.has("records")) {
      void decisions.refetch();
      void artifacts.refetch();
    }
  }, 400);
  const invalidate = (...what: Resource[]) => {
    for (const w of what) pending.current.add(w);
    flush();
  };

  const runListeners = useRef(new Set<(ev: RunEvent) => void>());
  const subscribeRunEvents = useCallback<RunEventSource>((listener) => {
    runListeners.current.add(listener);
    return () => {
      runListeners.current.delete(listener);
    };
  }, []);
  const [reconnects, setReconnects] = useState(0);

  useStream(
    { ticketId: id },
    {
      onEvent: (ev) => {
        if (ev.ticket_id && ev.ticket_id !== id) return;
        switch (ev.kind) {
          case "activity":
            switch (ev.activity) {
              case "ticket":
                invalidate("ticket", "records");
                break;
              case "run":
                invalidate("runs", "ticket");
                break;
              case "agent":
                invalidate("ticket");
                break;
              default:
                invalidate("ticket", "runs", "records");
            }
            break;
          case "run_event":
            if (ev.run_event) {
              for (const l of [...runListeners.current]) l(ev.run_event);
            }
            break;
          default:
            break;
        }
      },
      onReconnect: () => {
        setReconnects((n) => n + 1);
        invalidate("ticket", "runs", "records");
      },
    },
    id !== "",
  );

  const act = useAction();
  const confirm = useConfirm();
  const t = ticket.data;

  // Links from before tasks had pages: ?tab=runs, ?tab=records and a bare
  // ?run= on the ticket. Send them to where that content lives now.
  const legacyRun = view.kind === "overview" && selectedRun ? runs.data?.find((r) => r.id === selectedRun) : undefined;
  useEffect(() => {
    if (legacyRun) navigate(runPath(legacyRun), { replace: true });
  }, [legacyRun, navigate]);

  if (ticket.loading) return <Loading />;
  if (!t) {
    return (
      <div className="page">
        <ErrorNote message={ticket.error ?? tr("page.notFound")} onRetry={() => void ticket.refetch()} />
        <Link to="/">{tr("page.backToProjects")}</Link>
      </div>
    );
  }
  // A run link is redirected by the effect above once the runs are loaded,
  // so it lands on the run's task when it has one.
  const awaitingRun = selectedRun !== undefined && (runs.loading || legacyRun !== undefined);
  if (view.kind === "overview" && (legacyTab === "runs" || legacyTab === "records") && !awaitingRun) {
    return <Navigate to={`/tickets/${t.id}/history${selectedRun ? `?run=${selectedRun}` : ""}`} replace />;
  }

  const applyTicket = (next: TicketDetail) => {
    ticket.setData(next);
    invalidate("runs", "records");
  };
  const cancel = async () => {
    if (!(await confirm({
      title: tr("page.confirmCancel.title"),
      body: tr("page.confirmCancel.body"),
      action: tr("page.confirmCancel.action"),
      cancel: tr("page.confirmCancel.cancel"),
      danger: true,
    }))) return;
    const next = await act.run(() => api.cancelTicket(t.id));
    if (next) applyTicket(next);
  };
  const retry = async () => {
    const next = await act.run(() => api.retryTicket(t.id));
    if (next) applyTicket(next);
  };
  const onRunChanged = (run: Run) => runs.setData((prev) => prev?.map((r) => (r.id === run.id ? run : r)));

  if (view.kind === "task") {
    const task = t.tasks.find((k) => k.key === view.key);
    if (task) {
      return (
        <TaskView
          ticket={t}
          task={task}
          projectName={projectName}
          runs={runs}
          decisions={decisions}
          artifacts={artifacts}
          selectedRun={selectedRun}
          onSelectRun={selectRun}
          onRunChanged={onRunChanged}
          subscribe={subscribeRunEvents}
          reconnects={reconnects}
          onChat={() => scope.showChat("", `#${t.number}/${task.key} `)}
        />
      );
    }
  }
  const missing = view.kind === "unknown" || view.kind === "task";
  const fileCount = (artifacts.data ?? []).filter((a) => a.kind === "file").length;
  const hasFiles = fileCount > 0;
  // At plan review the decision card already lists every task.
  // The step waiting for a decision shows its own story or plan in the Now panel.
  const gate = t.phase === "review" ? t.status : undefined;
  const showTasks = t.tasks.length > 0 && gate !== "plan_review";

  return (
    <div className="page ticket-page">
      <nav className="crumbs" aria-label={tr("common:nav.breadcrumb")}>
        <Link to="/">{tr("common:nav.projects")}</Link>
        <span aria-hidden="true">/</span>
        <Link to={`/projects/${t.project_id}`}>{projectName ?? tr("crumbs.project")}</Link>
        <span aria-hidden="true">/</span>
        <span>#{t.number}</span>
      </nav>

      <header className="ticket-head">
        <div className="ticket-head-main">
          <h1>
            <span className="ticket-num num">#{t.number}</span> {t.title || tr("crumbs.untitledTicket")}
          </h1>
          <p className="muted small ticket-origin">
            {t.payer.you ? tr("page.paidByYou") : tr("page.paidBy", { name: t.payer.name })}
          </p>
          {t.brief && (
            <p className="muted small ticket-origin">
              <Trans
                t={tr}
                i18nKey={t.brief.source ? "page.fromBriefWithSource" : "page.fromBrief"}
                values={{ title: t.brief.title || tr("page.untitledBrief"), key: t.brief.key, source: t.brief.source }}
                components={{ goto: <Link to={`/projects/${t.project_id}#brief-${t.brief.brief_id}`} /> }}
              />
            </p>
          )}
          {(t.schedule_id || t.agent) && (
            <p className="muted small ticket-origin">
              {t.schedule_id && (
                <span>
                  <Trans
                    t={tr}
                    i18nKey="page.fromSchedule"
                    values={{ name: t.schedule_name || tr("page.untitledSchedule") }}
                    components={{ goto: <Link to={`/schedules/${t.schedule_id}`} /> }}
                  />
                </span>
              )}
              {t.schedule_id && t.agent && <span aria-hidden="true"> · </span>}
              {t.agent && (
                <span>
                  <Trans t={tr} i18nKey="page.handledBy" components={{ agent: <AgentName slug={t.agent} link /> }} />
                </span>
              )}
            </p>
          )}
          <div className="ticket-head-meta">
            <StatusBadge status={ticketStateKey(t)} />
            <span>
              <Money value={t.cost_usd} />
            </span>
            <span className="muted small">
              <Trans t={tr} i18nKey="page.updated" components={{ time: <RelTime ts={t.updated_at} /> }} />
            </span>
          </div>
        </div>
        <div className="ticket-head-actions">
          <button type="button" className="btn" onClick={() => scope.showChat("", `#${t.number} `)}>
            {tr("page.chatAboutTicket")}
          </button>
          {t.actions.cancel && <MoreMenu busy={act.busy} onCancel={() => void cancel()} />}
        </div>
      </header>

      {act.error && <ErrorNote message={act.error} />}
      {ticket.error && <ErrorNote message={tr("page.couldNotRefresh", { error: ticket.error })} onRetry={() => void ticket.refetch()} />}

      <Stepper steps={t.steps} status={t.status} />

      <nav className="tabs" aria-label={tr("page.tabs.label")}>
        <Link
          to={`/tickets/${t.id}`}
          className={`tab${view.kind !== "history" ? " tab-active" : ""}`}
          aria-current={view.kind !== "history" ? "page" : undefined}
        >
          {tr("page.tabs.overview")}
          {t.phase === "review" && <span className="tab-dot" aria-label={tr("page.tabs.needsYou")} />}
        </Link>
        <Link
          to={`/tickets/${t.id}/history`}
          className={`tab${view.kind === "history" ? " tab-active" : ""}`}
          aria-current={view.kind === "history" ? "page" : undefined}
        >
          {tr("page.tabs.history")}
          {(runs.data?.length ?? 0) > 0 && <span className="tab-count">{runs.data?.length}</span>}
        </Link>
      </nav>

      {missing && (
        <Empty title={view.kind === "task" ? tr("page.missingTask", { key: view.key }) : tr("page.pageNotFound")}>
          {tr("page.missingHint")}
        </Empty>
      )}

      {view.kind === "history" ? (
        <div className="ticket-sections">
          <section className="panel">
            <h2 className="panel-title">{tr("page.sections.runs")}</h2>
            <RunsPanel
              runs={runs.data}
              loading={runs.loading}
              error={runs.error}
              onRetry={() => void runs.refetch()}
              selectedId={selectedRun}
              onSelect={selectRun}
              onRunChanged={onRunChanged}
              subscribe={subscribeRunEvents}
              reconnects={reconnects}
            />
          </section>
          <section className="panel">
            <h2 className="panel-title">{tr("page.sections.decisions")}</h2>
            <Decisions q={decisions} />
          </section>
          <section className="panel">
            <h2 className="panel-title">{tr("page.sections.workingDocuments")}</h2>
            <Artifacts q={artifacts} />
          </section>
        </div>
      ) : (
        <div className="ticket-sections">
          <NowPanel
            ticket={t}
            artifacts={artifacts}
            busy={act.busy}
            onReviewed={applyTicket}
            onRetry={() => void retry()}
            onChat={() => scope.showChat("", `#${t.number} `)}
          />

          {showTasks &&
            (t.phase === "done" ? (
              <details className="card disclosure fold">
                <summary>
                  <h2>{tr("page.sections.tasks")}</h2>
                  <span className="muted small">
                    {tr("page.tasksDone", { done: t.progress.done, total: t.progress.total })}
                  </span>
                </summary>
                <TaskRows ticket={t} />
              </details>
            ) : (
              <section className="panel">
                <div className="panel-head">
                  <h2 className="panel-title">{tr("page.sections.tasks")}</h2>
                  <TaskProgress progress={t.progress} />
                </div>
                <TaskRows ticket={t} />
              </section>
            ))}

          {hasFiles && t.phase !== "done" && (
            <details className="card disclosure fold" open>
              <summary>
                <h2>{tr("page.sections.artifacts")}</h2>
                <span className="muted small">
                  {tr("page.fileCount", { count: fileCount })}
                </span>
              </summary>
              <Files q={artifacts} compact />
            </details>
          )}

          <details className="card disclosure fold brief-fold" open={t.tasks.length === 0 && t.phase !== "review"}>
            <summary>
              <h2>{tr("page.sections.brief")}</h2>
              <span className="muted small">
                {t.story
                  ? t.plan_summary
                    ? tr("page.briefSummary.requestStoryPlan")
                    : tr("page.briefSummary.requestStory")
                  : t.plan_summary
                    ? tr("page.briefSummary.requestPlan")
                    : tr("page.briefSummary.request")}
              </span>
            </summary>
            {t.schedule_id ? (
              // A scheduled run's request is the schedule's instructions, written
              // for the agents: folded, so the story below says it in plain words.
              <details className="brief-instructions">
                <summary>{tr("page.scheduleInstructions", { name: t.schedule_name ?? "" })}</summary>
                <Prose text={t.request} />
              </details>
            ) : (
              <>
                <h4>{tr("page.whatYouAskedFor")}</h4>
                <Prose text={t.request} />
              </>
            )}
            {t.story && gate !== "story_review" && (
              <>
                <h4>{tr("page.story")}</h4>
                <StoryView story={t.story} />
              </>
            )}
            {t.plan_summary && gate !== "plan_review" && (
              <>
                <h4>{tr("page.planSummary")}</h4>
                <Prose text={t.plan_summary} />
              </>
            )}
            <p className="muted small">
              <Trans t={tr} i18nKey="page.created" components={{ time: <RelTime ts={t.created_at} /> }} />
            </p>
          </details>
        </div>
      )}
    </div>
  );
}

/** Rare and destructive actions, kept out of the way of the main ones. */
function MoreMenu({ busy, onCancel }: { busy: boolean; onCancel: () => void }) {
  const { t } = useTranslation("tickets");
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  useDismiss(ref, open, () => setOpen(false));
  return (
    <div className="menu-wrap" ref={ref}>
      <button
        type="button"
        ref={button}
        className="btn btn-icon"
        aria-label={t("page.moreActions")}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <Icon name="more" />
      </button>
      {open && (
        <div className="menu" role="menu">
          <button
            type="button"
            role="menuitem"
            className="menu-item menu-item-danger"
            disabled={busy}
            onClick={() => {
              setOpen(false);
              // The menu goes away: the focus, and later the confirmation's, belongs on its button.
              button.current?.focus();
              onCancel();
            }}
          >
            {t("page.cancelTicket")}
          </button>
        </div>
      )}
    </div>
  );
}
