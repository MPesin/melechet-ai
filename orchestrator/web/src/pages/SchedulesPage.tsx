import { Trans, useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../api/client";
import { ScrollX } from "../components/ScrollX";
import { MonthSpend, RunOutcomeBadge, ScheduleHandler, ScheduleStateBadge } from "../components/ScheduleBits";
import { Empty, ErrorNote, Loading } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useDebounced, useNow } from "../hooks/util";
import { formatList as listFormat, formatStart, formatStartShort } from "../lib/format";
import { KIND_NOUN, nextStart } from "../lib/schedules";

/** Every schedule, across projects. */
export function SchedulesPage() {
  const { t } = useTranslation("schedules");
  const q = useQuery(() => api.listSchedules(), []);
  const refresh = useDebounced(() => void q.refetch(), 800);
  const now = useNow(60_000);
  useStream(
    {},
    {
      onEvent: (ev) => {
        if (ev.kind === "activity" && ev.activity === "schedule") refresh();
      },
      onReconnect: refresh,
    },
  );

  const list = q.data ?? [];
  const paused = list.filter((s) => s.state === "paused");

  return (
    <div className="page">
      <div className="page-head">
        <h1>{t("list.title")}</h1>
      </div>
      <p className="muted section-hint">{t("list.hint")}</p>

      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}

      {paused.length > 1 && (
        <div className="note note-warning" role="status">
          <span className="note-text">
            <Trans
              t={t}
              i18nKey="list.pausedMany"
              values={{ count: paused.length, names: listFormat(paused.map((s) => s.name)) }}
              components={{ strong: <strong /> }}
            />
          </span>
        </div>
      )}
      {paused.length === 1 && paused.map((s) => (
        <div className="note note-warning" role="status" key={s.id}>
          <span className="note-text">
            <Trans
              t={t}
              i18nKey={s.pause_reason ? "list.pausedNoteWithReason" : "list.pausedNote"}
              values={{ name: s.name, reason: s.pause_reason }}
              components={{ strong: <strong /> }}
            />
          </span>
          <Link to={`/schedules/${s.id}`} className="btn btn-small">
            {t("list.openIt")}
          </Link>
        </div>
      ))}

      {q.data && list.length === 0 && (
        <Empty title={t("list.emptyTitle")}>
          <Trans t={t} i18nKey="list.emptyBody" components={{ goto: <Link to="/" /> }} />
        </Empty>
      )}

      {list.length > 0 && (
        <ScrollX className="card sched-table-wrap" label={t("list.title")}>
          <table className="sched-table" role="table">
            <thead role="rowgroup">
              <tr role="row">
                <th role="columnheader" scope="col">{t("list.columns.schedule")}</th>
                <th role="columnheader" scope="col">{t("list.columns.does")}</th>
                <th role="columnheader" scope="col">{t("list.columns.when")}</th>
                <th role="columnheader" scope="col">{t("list.columns.next")}</th>
                <th role="columnheader" scope="col">{t("list.columns.last")}</th>
                <th role="columnheader" scope="col">{t("list.columns.handledBy")}</th>
                <th role="columnheader" scope="col" className="num-col">{t("list.columns.thisMonth")}</th>
              </tr>
            </thead>
            <tbody role="rowgroup">
              {list.map((s) => {
                const next = nextStart(s);
                return (
                  <tr key={s.id} role="row">
                    <th role="rowheader" scope="row" data-label={t("list.columns.schedule")}>
                      <span className="sched-name">
                        <Link to={`/schedules/${s.id}`}>{s.name}</Link>
                        <span className="muted small">
                          <Link to={`/projects/${s.project_id}`} className="sched-project">
                            {s.project_name}
                          </Link>
                          {s.all_projects && t("list.coversAllProjects")}
                        </span>
                      </span>
                    </th>
                    <td role="cell" data-label={t("list.columns.does")}>
                      {KIND_NOUN[s.kind]}
                    </td>
                    <td role="cell" data-label={t("list.columns.when")} className="sched-detail">
                      {s.sentence}
                    </td>
                    <td role="cell" data-label={t("list.columns.next")} className="sched-nowrap">
                      {next ? (
                        <time dateTime={next} title={formatStart(next, s.timezone)}>
                          {formatStartShort(next, s.timezone, now)}
                        </time>
                      ) : s.state === "active" ? (
                        <span className="muted">{t("list.none")}</span>
                      ) : (
                        <ScheduleStateBadge state={s.state} />
                      )}
                    </td>
                    <td role="cell" data-label={t("list.columns.last")}>
                      {s.last_run ? (
                        <RunOutcomeBadge status={s.last_run.status} step={s.last_run.step} />
                      ) : (
                        <span className="muted">{t("list.notStartedYet")}</span>
                      )}
                    </td>
                    <td role="cell" data-label={t("list.columns.handledBy")}>
                      <ScheduleHandler schedule={s} />
                    </td>
                    <td role="cell" data-label={t("list.columns.thisMonth")} className="num-col">
                      <MonthSpend schedule={s} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </ScrollX>
      )}
    </div>
  );
}
