import { useCallback, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { api } from "../api/client";
import type { RunEvent } from "../api/types";
import { useDeclareProject, useProjectScope } from "../components/ProjectScope";
import { RunAgents, RunOutcomeBadge } from "../components/ScheduleBits";
import { RunsPanel } from "../components/ticket/RunsPanel";
import type { RunEventSource } from "../components/ticket/Transcript";
import { useConfirm } from "../components/Confirm";
import { Empty, ErrorNote, Loading, Money, PathText, Prose, RelTime } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useAction, useDebounced } from "../hooks/util";
import { formatDateTime } from "../lib/format";

/**
 * One start of a work schedule: what the agent did, what the reviewer found,
 * the files it changed, and the transcripts of the agents behind it. A run
 * still being done can be stopped here.
 */
export function ScheduleRunPage() {
  const { t } = useTranslation("schedules");
  const { t: tc } = useTranslation();
  const { id = "" } = useParams();
  const [search, setSearch] = useSearchParams();
  const q = useQuery(() => api.getScheduleRun(id), [id]);
  const d = q.data?.run.id === id ? q.data : undefined;
  useDeclareProject(d?.project_id);
  const scope = useProjectScope();
  const act = useAction();
  const confirm = useConfirm();

  const refresh = useDebounced(() => void q.refetch(), 400);
  const runListeners = useRef(new Set<(ev: RunEvent) => void>());
  const subscribe = useCallback<RunEventSource>((listener) => {
    runListeners.current.add(listener);
    return () => {
      runListeners.current.delete(listener);
    };
  }, []);
  const [reconnects, setReconnects] = useState(0);
  const runIds = new Set((d?.runs ?? []).map((r) => r.id));
  // A schedule run has no ticket to narrow the stream to; its own runs are picked out here.
  useStream(
    {},
    {
      onEvent: (ev) => {
        if (ev.kind === "activity" && (ev.activity === "schedule" || ev.activity === "run")) refresh();
        if (ev.kind === "run_event" && ev.run_event && runIds.has(ev.run_event.run_id)) {
          for (const l of [...runListeners.current]) l(ev.run_event);
        }
      },
      onReconnect: () => {
        setReconnects((n) => n + 1);
        refresh();
      },
    },
    id !== "",
  );

  if (!d) {
    if (q.loading || q.data) return <Loading />;
    return (
      <div className="page">
        <ErrorNote message={q.error ?? t("run.notFound")} onRetry={() => void q.refetch()} />
        <Link to="/schedules">{t("backToSchedules")}</Link>
      </div>
    );
  }

  const r = d.run;
  const working = r.status === "started" && r.step !== undefined;
  const cancel = async () => {
    if (!(await confirm({
      title: t("run.stopConfirm.title"),
      body: t("run.stopConfirm.body"),
      action: t("run.stopConfirm.action"),
      cancel: t("run.stopConfirm.cancel"),
      danger: true,
    }))) return;
    if (await act.run(() => api.cancelScheduleRun(r.id))) void q.refetch();
  };
  const selected = search.get("run") ?? undefined;
  const select = (runId: string | undefined) => {
    const next = new URLSearchParams(search);
    if (runId) next.set("run", runId);
    else next.delete("run");
    setSearch(next, { replace: true });
  };

  return (
    <div className="page">
      <nav className="crumbs" aria-label={tc("nav.breadcrumb")}>
        <Link to="/">{tc("nav.projects")}</Link>
        <span aria-hidden="true">/</span>
        {d.project_id && (
          <>
            <Link to={`/projects/${d.project_id}`}>{scope.project?.name ?? t("projectFallback")}</Link>
            <span aria-hidden="true">/</span>
          </>
        )}
        <Link to={`/schedules/${r.schedule_id}`}>{d.schedule_name}</Link>
        <span aria-hidden="true">/</span>
        <span>{formatDateTime(r.scheduled_for)}</span>
      </nav>

      <header className="ticket-head">
        <div className="ticket-head-main">
          <h1 className="sched-title">
            {d.schedule_name} <RunOutcomeBadge status={r.status} step={r.step} />
          </h1>
          <p className="muted sched-summary">
            <Trans
              t={t}
              i18nKey={r.origin === "manual" ? "run.summaryManual" : "run.summary"}
              values={{ when: formatDateTime(r.scheduled_for) }}
              components={{ agents: <RunAgents agents={r.agents} />, money: <Money value={r.cost_usd} /> }}
            />
          </p>
        </div>
        {working && (
          <div className="ticket-head-actions sched-actions">
            <button type="button" className="btn btn-danger-outline" disabled={act.busy} onClick={() => void cancel()}>
              {act.busy ? t("run.stopping") : t("run.stop")}
            </button>
          </div>
        )}
      </header>
      {act.error && <ErrorNote message={act.error} />}
      {q.error && <ErrorNote message={t("couldNotRefresh", { error: q.error })} onRetry={() => void q.refetch()} />}

      <section className="card overview-card">
        <h2>{t("run.whatHappened")}</h2>
        <p>{r.detail}</p>
        <p className="muted small">
          <Trans t={t} i18nKey="run.startedNote" components={{ time: <RelTime ts={r.created_at} /> }} />
        </p>
      </section>

      {d.files.length > 0 && (
        <section className="section">
          <h2>{t("run.filesChanged")}</h2>
          <ul className="rows file-rows">
            {d.files.map((a) => (
              <li key={a.id}>
                <button
                  type="button"
                  className="row row-link file-row"
                  aria-pressed={scope.openArtifact?.id === a.id}
                  onClick={() => scope.showArtifact(a)}
                >
                  <span className="file-name mono">
                    <PathText path={a.name} />
                  </span>
                  <span className="record-meta muted small">
                    <RelTime ts={a.created_at} />
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      {r.handoff && (
        <section className="card overview-card">
          <h2>{t("run.whatAgentDid")}</h2>
          <Prose text={r.handoff} />
        </section>
      )}
      {r.review && (
        <section className="card overview-card">
          <h2>{t("run.whatReviewerFound")}</h2>
          <Prose text={r.review} />
        </section>
      )}
      {r.security && (
        <section className="card overview-card">
          <h2>{t("run.whatSecurityFound")}</h2>
          <Prose text={r.security} />
        </section>
      )}
      {r.blocked_hosts && r.blocked_hosts.length > 0 && (
        <section className="card overview-card">
          <h2>{t("run.blockedTitle")}</h2>
          <p>{t("run.blockedBody")}</p>
          <ul>
            {r.blocked_hosts.map((h) => (
              <li key={h} className="mono">
                {h}
              </li>
            ))}
          </ul>
          <p className="muted small">
            <Trans
              t={t}
              i18nKey="run.blockedHint"
              components={{ goto: <Link to={`/schedules/${r.schedule_id}`} /> }}
            />
          </p>
        </section>
      )}

      <section className="section">
        <h2>{t("run.agentRuns")}</h2>
        {d.runs.length === 0 ? (
          <Empty title={t("run.noAgentTitle")}>{t("run.noAgentBody")}</Empty>
        ) : (
          <RunsPanel
            runs={d.runs}
            loading={false}
            error={undefined}
            onRetry={() => void q.refetch()}
            selectedId={selected}
            onSelect={select}
            onRunChanged={() => void q.refetch()}
            subscribe={subscribe}
            reconnects={reconnects}
          />
        )}
      </section>
    </div>
  );
}
