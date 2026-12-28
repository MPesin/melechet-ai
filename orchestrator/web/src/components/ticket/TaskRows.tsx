import { Trans, useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import type { Task, TicketDetail } from "../../api/types";
import { taskFact, taskPath } from "../../lib/tickets";
import { StatusMark, statusTone } from "../ui";

/** How far the tasks are, in words and as a bar. The counts come from the server. */
export function TaskProgress({ progress }: { progress: TicketDetail["progress"] }) {
  const { t } = useTranslation("tickets");
  const { total, done, active, failed } = progress;
  const rest = Math.max(0, total - done - active - failed);
  const parts = [
    { key: "done", n: done, cls: "seg-success", text: t("taskProgress.done", { count: done }) },
    { key: "active", n: active, cls: "seg-active", text: t("taskProgress.active", { count: active }) },
    { key: "failed", n: failed, cls: "seg-danger", text: t("taskProgress.failed", { count: failed }) },
    { key: "todo", n: rest, cls: "", text: t("taskProgress.todo", { count: rest }) },
  ].filter((p) => p.n > 0);
  return (
    <div className="task-rollup">
      <span className="task-rollup-text">
        <Trans
          t={t}
          i18nKey={failed > 0 ? "taskProgress.rollupWithFailed" : "taskProgress.rollup"}
          values={{ done, total, failed }}
          components={{ num: <strong className="num" />, danger: <span className="danger" /> }}
        />
      </span>
      <div className="segbar" role="img" aria-label={parts.map((p) => p.text).join(", ")}>
        {parts.map((p) => (
          <span key={p.key} className={`seg ${p.cls}`} style={{ flexGrow: p.n }} title={p.text} />
        ))}
      </div>
    </div>
  );
}

/**
 * One line per task, in plan order with anything failed first. Each line says
 * the single most useful thing about the task and opens the task's own page.
 */
export function TaskRows({ ticket, currentKey }: { ticket: TicketDetail; currentKey?: string }) {
  const tasks: Task[] = [
    ...ticket.tasks.filter((t) => t.status === "failed"),
    ...ticket.tasks.filter((t) => t.status !== "failed"),
  ];
  return (
    <ul className="rows task-rows">
      {tasks.map((t) => {
        const tone = statusTone(t.status);
        return (
          <li key={t.id}>
            <Link
              to={taskPath(ticket.id, t.key)}
              className={`row row-link task-row task-row-${tone}`}
              aria-current={t.key === currentKey ? "page" : undefined}
            >
              <StatusMark status={t.status} />
              <span className="task-key">{t.key}</span>
              <span className="task-row-title">{t.title}</span>
              <span className="task-row-fact" title={taskFact(t, ticket.id)}>
                {taskFact(t, ticket.id)}
              </span>
            </Link>
          </li>
        );
      })}
    </ul>
  );
}
