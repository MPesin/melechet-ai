import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router-dom";
import { api } from "../api/client";
import type { Schedule, ScheduleRun } from "../api/types";
import { useDeclareProject, useProjectScope } from "../components/ProjectScope";
import { ScrollX } from "../components/ScrollX";
import { MonthSpend, RunAgents, RunOutcomeBadge, ScheduleHandler, ScheduleStateBadge } from "../components/ScheduleBits";
import { draftFromSchedule, draftMissing, ScheduleFields, updateBody } from "../components/ScheduleForm";
import { useConfirm } from "../components/Confirm";
import { Empty, ErrorNote, Loading, MissingNote, Money, Prose, RelTime } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useAction, useDebounced, useMissing } from "../hooks/util";
import { formatBudget, formatCount, formatDateTime, formatStart } from "../lib/format";
import { KIND_DOES, nextStart, runOutcome } from "../lib/schedules";
import { Icon } from "../components/icons";

const HISTORY_SHOWN = 20;

/** One schedule: what it does, when it next starts, and how every start went. */
export function SchedulePage() {
  const { t } = useTranslation("schedules");
  const { t: tc } = useTranslation();
  const { id = "" } = useParams();
  const navigate = useNavigate();
  const q = useQuery(() => api.getSchedule(id), [id]);
  const runs = useQuery(() => api.listScheduleRuns(id), [id]);
  // While switching schedules, `q.data` is briefly the previous one.
  const s = q.data?.id === id ? q.data : undefined;
  useDeclareProject(s?.project_id);
  const scope = useProjectScope();

  const refresh = useDebounced(() => {
    void q.refetch();
    void runs.refetch();
  }, 400);
  useStream(
    { projectId: s?.project_id },
    {
      onEvent: (ev) => {
        if (ev.kind === "activity" && ev.activity === "schedule") refresh();
      },
      onReconnect: refresh,
    },
    s !== undefined,
  );

  const act = useAction();
  const confirm = useConfirm();
  const [editing, setEditing] = useState(false);
  const [started, setStarted] = useState<ScheduleRun>();
  const [showAll, setShowAll] = useState(false);
  useEffect(() => {
    setEditing(false);
    setStarted(undefined);
    setShowAll(false);
  }, [id]);

  if (!s) {
    if (q.loading || q.data) return <Loading />;
    return (
      <div className="page">
        <ErrorNote message={q.error ?? t("schedule.notFound")} onRetry={() => void q.refetch()} />
        <Link to="/schedules">{t("backToSchedules")}</Link>
      </div>
    );
  }

  const apply = (next: Schedule) => {
    q.setData(next);
    scope.refresh();
  };
  const startNow = async () => {
    setStarted(undefined);
    const run = await act.run(() => api.startScheduleNow(s.id));
    if (!run) return;
    setStarted(run);
    runs.setData((prev) => [run, ...(prev ?? []).filter((r) => r.id !== run.id)]);
    refresh();
    scope.refresh();
  };
  const pause = async () => {
    const next = await act.run(() => api.pauseSchedule(s.id));
    if (next) apply(next);
  };
  const resume = async () => {
    const next = await act.run(() => api.resumeSchedule(s.id));
    if (next) apply(next);
  };
  const remove = async () => {
    if (!(await confirm({
      title: t("schedule.deleteConfirm.title", { name: s.name }),
      body: t("schedule.deleteConfirm.body"),
      action: t("schedule.deleteConfirm.action"),
      cancel: t("schedule.deleteConfirm.cancel"),
      danger: true,
    }))) return;
    const ok = await act.run(async () => {
      await api.deleteSchedule(s.id);
      return true;
    });
    if (ok) {
      scope.refresh();
      navigate(`/projects/${s.project_id}`);
    }
  };

  const next = nextStart(s);
  const after = s.state === "active" ? s.upcoming.filter((at) => at !== next).slice(0, 2) : [];
  const history = runs.data ?? [];
  const shown = showAll ? history : history.slice(0, HISTORY_SHOWN);

  return (
    <div className="page">
      <nav className="crumbs" aria-label={tc("nav.breadcrumb")}>
        <Link to="/">{tc("nav.projects")}</Link>
        <span aria-hidden="true">/</span>
        <Link to={`/projects/${s.project_id}`}>{s.project_name || t("projectFallback")}</Link>
        <span aria-hidden="true">/</span>
        <Link to="/schedules">{tc("nav.schedules")}</Link>
        <span aria-hidden="true">/</span>
        <span>{s.name}</span>
      </nav>

      <header className="ticket-head">
        <div className="ticket-head-main">
          <h1 className="sched-title">
            {s.name} <ScheduleStateBadge state={s.state} />
          </h1>
          <p className="muted sched-summary">
            {KIND_DOES[s.kind]} · {s.sentence} · {s.timezone.replace(/_/g, " ")}
            {s.all_projects && <> · {t("schedule.coversAllYourProjects")}</>}
            {s.web_search && <> · {t("schedule.maySearchWeb")}</>}
          </p>
          <p className="sched-next">
            {next ? (
              <>
                <strong>{t("schedule.next", { when: formatStart(next, s.timezone) })}</strong>
                <span className="muted">
                  {" "}
                  · <RelTime ts={next} />
                  {after.length > 0 && (
                    <>
                      {" "}
                      ·{" "}
                      {t("schedule.then", {
                        list: after.map((at) => formatStart(at, s.timezone)).join(t("listSeparator")),
                      })}
                    </>
                  )}
                </span>
              </>
            ) : (
              <span className="muted">
                {s.state === "paused" ? t("schedule.noNextWhilePaused") : t("schedule.noMoreStarts")}
              </span>
            )}
          </p>
        </div>
        <div className="ticket-head-actions sched-actions">
          {/* A paused schedule's next step is usually to resume it, so that
              leads; Start now is the main action of a running one. */}
          {s.state === "paused" && (
            <button type="button" className="btn btn-primary" disabled={act.busy} onClick={() => void resume()}>
              {t("schedule.resume")}
            </button>
          )}
          <button
            type="button"
            className={`btn${s.state === "paused" ? "" : " btn-primary"}`}
            disabled={act.busy}
            onClick={() => void startNow()}
          >
            {t("schedule.startNow")}
          </button>
          {s.state === "active" && (
            <button type="button" className="btn" disabled={act.busy} onClick={() => void pause()}>
              {t("schedule.pause")}
            </button>
          )}
          <button
            type="button"
            className="btn"
            aria-expanded={editing}
            disabled={act.busy}
            onClick={() => setEditing((v) => !v)}
          >
            {tc("actions.edit")}
          </button>
          <button type="button" className="btn btn-danger-outline" disabled={act.busy} onClick={() => void remove()}>
            {tc("actions.delete")}
          </button>
        </div>
      </header>

      {s.state === "paused" && (
        <div className="note note-warning" role="status">
          <span className="note-text">
            <Trans
              t={t}
              i18nKey={s.pause_reason ? "schedule.pausedNoteWithReason" : "schedule.pausedNote"}
              values={{ reason: s.pause_reason }}
              components={{ strong: <strong /> }}
            />
          </span>
        </div>
      )}
      {act.error && <ErrorNote message={act.error} />}
      {q.error && <ErrorNote message={t("couldNotRefresh", { error: q.error })} onRetry={() => void q.refetch()} />}
      <p className="request-confirm sched-status" role="status">
        {started && !act.busy && !act.error && (
          <>
            <Icon name="check" size={14} />{" "}
            {t("schedule.startedNow", { outcome: runOutcome(started.status, started.step).inline })}{" "}
            {started.detail}
            {started.step && (
              <>
                {" "}
                <Trans
                  t={t}
                  i18nKey="schedule.followRun"
                  components={{ goto: <Link to={`/schedule-runs/${started.id}`} /> }}
                />
              </>
            )}
          </>
        )}
      </p>

      {editing ? (
        <EditForm
          key={s.id}
          schedule={s}
          onSaved={(next) => {
            apply(next);
            setEditing(false);
          }}
          onCancel={() => setEditing(false)}
        />
      ) : (
        <>
          <div className="tiles sched-tiles">
            <Tile
              label={t("schedule.tiles.starts")}
              value={<span className="num">{formatCount(s.runs)}</span>}
              hint={
                s.last_run ? (
                  <Trans
                    t={t}
                    i18nKey="schedule.tiles.lastStart"
                    values={{ outcome: runOutcome(s.last_run.status).inline }}
                    components={{ time: <RelTime ts={s.last_run.scheduled_for} /> }}
                  />
                ) : (
                  t("schedule.tiles.notStartedYet")
                )
              }
            />
            <Tile
              label={t("schedule.tiles.spentThisMonth")}
              value={<MonthSpend schedule={s} />}
              hint={
                s.kind === "reminder"
                  ? t("schedule.tiles.remindersRunNoAgent")
                  : s.monthly_usd
                    ? t("schedule.tiles.pausesAtLimit")
                    : t("schedule.tiles.noMonthlyLimit")
              }
            />
            <Tile
              label={t("schedule.tiles.handledBy")}
              text
              value={<ScheduleHandler schedule={s} />}
              hint={
                s.kind === "reminder"
                  ? t("schedule.tiles.reminderIsNotification")
                  : s.kind === "briefing"
                    ? t("schedule.tiles.briefingArrivesInChat")
                    : t("schedule.tiles.workReviewed")
              }
            />
            {s.kind === "work" && (
              <Tile
                label={t("schedule.tiles.perRun")}
                value={<span className="num">{formatBudget(s.max_run_usd)}</span>}
                hint={t("schedule.tiles.perRunHint")}
              />
            )}
            {s.kind === "work" && (
              <Tile
                label={t("schedule.tiles.sites")}
                value={
                  s.allowed_hosts.length > 0 ? (
                    <span className="num">{formatCount(s.allowed_hosts.length)}</span>
                  ) : (
                    t("schedule.tiles.sitesNone")
                  )
                }
                hint={t(s.allowed_hosts.length > 0 ? "schedule.tiles.sitesHint" : "schedule.tiles.sitesNoneHint")}
              />
            )}
          </div>

          <section className="card overview-card">
            <h2>{t("schedule.whatItAsksFor")}</h2>
            <Prose text={s.instruction} />
            {s.kind === "work" && s.allowed_hosts.length > 0 && (
              <>
                <h3 className="sched-sites-title">{t("schedule.tiles.sites")}</h3>
                <ul className="chips sched-sites" aria-label={t("schedule.tiles.sites")}>
                  {s.allowed_hosts.map((h) => (
                    <li key={h} className="chip">
                      {h}
                    </li>
                  ))}
                </ul>
              </>
            )}
            <p className="muted small">
              <Trans
                t={t}
                i18nKey={s.created_by && s.created_by !== "user" ? "schedule.createdByAgent" : "schedule.created"}
                values={{ agent: s.created_by }}
                components={{ time: <RelTime ts={s.created_at} /> }}
              />
            </p>
          </section>
        </>
      )}

      <section className="section">
        <h2>{t("schedule.history.title")}</h2>
        {runs.loading && <Loading />}
        {runs.error && <ErrorNote message={runs.error} onRetry={() => void runs.refetch()} />}
        {runs.data && history.length === 0 && (
          <Empty title={t("schedule.history.emptyTitle")}>{t("schedule.history.emptyBody")}</Empty>
        )}
        {history.length > 0 && (
          <ScrollX className="card sched-table-wrap" label={t("schedule.history.title")}>
            <table className="sched-table" role="table">
              <thead role="rowgroup">
                <tr role="row">
                  <th role="columnheader" scope="col">{t("schedule.history.columns.when")}</th>
                  <th role="columnheader" scope="col">{t("schedule.history.columns.run")}</th>
                  <th role="columnheader" scope="col">{t("schedule.history.columns.outcome")}</th>
                  <th role="columnheader" scope="col">{t("schedule.history.columns.handledBy")}</th>
                  <th role="columnheader" scope="col">{t("schedule.history.columns.whatHappened")}</th>
                  <th role="columnheader" scope="col" className="num-col">{t("schedule.history.columns.cost")}</th>
                </tr>
              </thead>
              <tbody role="rowgroup">
                {shown.map((r) => (
                  <tr key={r.id} role="row">
                    <td role="cell" data-label={t("schedule.history.columns.when")} className="sched-nowrap">
                      {formatDateTime(r.scheduled_for)}
                      {r.origin === "manual" && <span className="muted small"> · {t("startedByYou")}</span>}
                    </td>
                    <td role="cell" data-label={t("schedule.history.columns.run")} className="sched-nowrap">
                      {r.ticket_id ? (
                        <Link to={`/tickets/${r.ticket_id}`} title={r.ticket_title}>
                          {t("schedule.history.ticket", { number: r.ticket_number })}
                        </Link>
                      ) : s.kind === "work" && r.status !== "skipped" && r.status !== "missed" ? (
                        <Link to={`/schedule-runs/${r.id}`}>{t("schedule.history.open")}</Link>
                      ) : (
                        <span className="muted">–</span>
                      )}
                    </td>
                    <td role="cell" data-label={t("schedule.history.columns.outcome")}>
                      <RunOutcomeBadge status={r.status} step={r.step} />
                    </td>
                    <td role="cell" data-label={t("schedule.history.columns.handledBy")}>
                      <RunAgents agents={r.agents} />
                    </td>
                    <td role="cell" data-label={t("schedule.history.columns.whatHappened")} className="sched-detail">
                      <Prose text={r.detail} />
                    </td>
                    <td role="cell" data-label={t("schedule.history.columns.cost")} className="num-col">
                      {r.cost_usd > 0 ? <Money value={r.cost_usd} /> : <span className="muted">–</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollX>
        )}
        {history.length > HISTORY_SHOWN && (
          <button
            type="button"
            className="link-btn sched-more"
            aria-expanded={showAll}
            onClick={() => setShowAll((v) => !v)}
          >
            {showAll ? t("schedule.history.showFewer") : t("schedule.history.showAll", { count: history.length })}
          </button>
        )}
      </section>
    </div>
  );
}

function Tile({ label, value, hint, text = false }: { label: string; value: ReactNode; hint: ReactNode; text?: boolean }) {
  return (
    <div className="tile">
      <div className="tile-label">{label}</div>
      <div className={`tile-value${text ? " tile-value-text" : ""}`}>{value}</div>
      <div className="tile-hint muted small">{hint}</div>
    </div>
  );
}

function EditForm({
  schedule: s,
  onSaved,
  onCancel,
}: {
  schedule: Schedule;
  onSaved: (s: Schedule) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation("schedules");
  const { t: tc } = useTranslation();
  const id = useId();
  const act = useAction();
  const { agents } = useProjectScope();
  const [draft, setDraft] = useState(() => draftFromSchedule(s));
  const [instruction, setInstruction] = useState(s.instruction);

  const body = updateBody(draft, instruction.trim(), s);
  const dirty = Object.keys(body).length > 0;
  const missing = instruction.trim() === "" ? t("schedule.edit.missingInstruction") : draftMissing(draft);
  const need = useMissing(missing);
  const instructionInput = useRef<HTMLTextAreaElement>(null);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!dirty || act.busy || !need.check(instruction.trim() === "" ? instructionInput.current : undefined)) return;
    const next = await act.run(() => api.updateSchedule(s.id, body));
    if (next) onSaved(next);
  };

  return (
    <form className="card request-box" noValidate onSubmit={(e) => void save(e)} aria-label={t("schedule.edit.formLabel", { name: s.name })}>
      <h2>{t("schedule.edit.title")}</h2>
      <p className="note sched-banner">
        <span className="note-text">
          {t("schedule.edit.appliesFromNext")}
          {s.kind === "work" && <> {t("schedule.edit.securityCheck")}</>}
        </span>
      </p>
      <div className="sched-row">
        <label className="sched-label" htmlFor={`${id}-instruction`}>
          {t(`schedule.instructionLabel.${s.kind}`)}
        </label>
        <div className="sched-body">
          <textarea
            id={`${id}-instruction`}
            ref={instructionInput}
            rows={4}
            value={instruction}
            onChange={(e) => setInstruction(e.target.value)}
          />
        </div>
      </div>
      <ScheduleFields
        draft={draft}
        onChange={(patch) => setDraft((prev) => ({ ...prev, ...patch }))}
        agents={agents}
        mode="edit"
        timezone={s.timezone}
        timezoneNote={t("schedule.edit.timezoneNote", { zone: s.timezone.replace(/_/g, " ") })}
      />
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary" disabled={!dirty || act.busy}>
          {act.busy ? tc("actions.saving") : t("schedule.edit.saveChanges")}
        </button>
        <button type="button" className="btn" disabled={act.busy} onClick={onCancel}>
          {tc("actions.cancel")}
        </button>
        <MissingNote note={need.note ?? (instruction.trim() !== "" ? missing : undefined)} id={need.id} />
      </div>
    </form>
  );
}
