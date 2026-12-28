import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../../api/client";
import type { Agent, Story, Task, TicketDetail } from "../../api/types";
import { useAction, useMissing } from "../../hooks/util";
import { markdownInline } from "../../lib/markdown";
import { Chip, Empty, ErrorNote, MissingNote, Prose } from "../ui";
import { Icon } from "../icons";

type Props = { ticket: TicketDetail; onReviewed: (next: TicketDetail) => void };

/** The decision the user owes at the current gate. Renders nothing when no gate is open. */
export function GatePanel({ ticket, onReviewed }: Props) {
  const { t } = useTranslation("tickets");
  switch (ticket.status) {
    case "story_review":
      return (
        <Gate
          ticket={ticket}
          onReviewed={onReviewed}
          title={t("gate.story.title")}
          intro={t("gate.story.intro")}
          approveLabel={t("gate.story.approve")}
          commentHint={t("gate.story.commentHint")}
        >
          {ticket.story ? <StoryView story={ticket.story} /> : <Empty title={t("gate.story.unavailable")} />}
        </Gate>
      );
    case "agent_review":
      return (
        <Gate
          ticket={ticket}
          onReviewed={onReviewed}
          title={t("gate.agents.title")}
          intro={t("gate.agents.intro")}
          approveLabel={t("gate.agents.approve", { count: ticket.pending_agents.length })}
          commentHint={t("gate.agents.commentHint")}
        >
          {ticket.pending_agents.length === 0 && <Empty title={t("gate.agents.none")} />}
          <ul className="gate-agents">
            {ticket.pending_agents.map((a) => (
              <li key={a.slug}>
                <PendingAgent agent={a} />
              </li>
            ))}
          </ul>
        </Gate>
      );
    case "plan_review":
      return (
        <Gate
          ticket={ticket}
          onReviewed={onReviewed}
          title={t("gate.plan.title")}
          intro={t("gate.plan.intro")}
          approveLabel={t("gate.plan.approve")}
          commentHint={t("gate.plan.commentHint")}
        >
          {ticket.plan_summary && <Prose text={ticket.plan_summary} />}
          <Overlaps ticket={ticket} />
          <PlanTasks tasks={ticket.tasks} />
        </Gate>
      );
    case "acceptance":
      return <AcceptanceGate ticket={ticket} onReviewed={onReviewed} />;
    default:
      return null;
  }
}

function Gate({
  ticket,
  onReviewed,
  title,
  intro,
  approveLabel,
  commentHint,
  approveMissing,
  approveHint,
  approveField,
  children,
}: Props & {
  title: string;
  intro: string;
  approveLabel: string;
  commentHint: string;
  /** Why this cannot be approved yet. Approving is refused while it is set. */
  approveMissing?: string;
  /** Shown beside the buttons until then. */
  approveHint?: string;
  /** What to fill first, for the focus. */
  approveField?: () => HTMLElement | null;
  children: ReactNode;
}) {
  const { t } = useTranslation(["tickets", "common"]);
  const act = useAction();
  const [rejecting, setRejecting] = useState(false);
  const [feedback, setFeedback] = useState("");
  const comment = useRef<HTMLTextAreaElement>(null);
  const need = useMissing(feedback.trim() === "" ? t("gate.commentMissing") : undefined);
  const approveNeed = useMissing(approveMissing);

  // A new gate (or the same gate after rework) starts with a clean form.
  useEffect(() => {
    setRejecting(false);
    setFeedback("");
    need.reset();
    approveNeed.reset();
    act.clearError();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ticket.id, ticket.status]);

  const send = async (approve: boolean) => {
    if (act.busy) return;
    if (approve ? !approveNeed.check(approveField?.()) : !need.check(comment.current)) return;
    const text = feedback.trim();
    const next = await act.run(() =>
      api.reviewTicket(ticket.id, approve ? { approve: true } : { approve: false, feedback: text }),
    );
    if (next) onReviewed(next);
  };

  return (
    <section className="gate card" aria-label={title}>
      <div className="gate-head">
        <span className="gate-flag">{t("gate.yourDecision")}</span>
        <h2>{title}</h2>
        <p className="muted">{intro}</p>
      </div>
      <div className="gate-body">{children}</div>
      {act.error && <ErrorNote message={act.error} />}
      {rejecting ? (
        <div className="gate-reject">
          <label className="field">
            <span className="field-label">{t("gate.yourComment")}</span>
            <textarea
              ref={comment}
              rows={3}
              autoFocus
              value={feedback}
              onChange={(e) => setFeedback(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !act.busy) void send(false);
              }}
              placeholder={t("gate.commentPlaceholder")}
            />
            <span className="field-hint muted small">{t("gate.commentHint", { hint: commentHint })}</span>
          </label>
          <div className="form-actions">
            <button
              type="button"
              className="btn btn-primary"
              disabled={act.busy}
              onClick={() => void send(false)}
            >
              {act.busy ? t("gate.sending") : t("gate.sendComment")}
            </button>
            <button type="button" className="btn" disabled={act.busy} onClick={() => {
                setRejecting(false);
                need.reset();
              }}>
              {t("common:actions.cancel")}
            </button>
            <MissingNote note={need.note} id={need.id} />
          </div>
        </div>
      ) : (
        <div className="form-actions">
          <button
            type="button"
            className="btn btn-primary"
            disabled={act.busy}
            onClick={() => void send(true)}
          >
            {act.busy ? t("gate.sending") : approveLabel}
          </button>
          <button type="button" className="btn" disabled={act.busy} onClick={() => setRejecting(true)}>
            {t("gate.comment")}
          </button>
          {approveMissing && !approveNeed.note && approveHint && <span className="muted small">{approveHint}</span>}
          <MissingNote note={approveNeed.note} id={approveNeed.id} />
        </div>
      )}
    </section>
  );
}

export function StoryView({ story }: { story: Story }) {
  const { t } = useTranslation("tickets");
  return (
    <div className="story">
      <h3>{story.title}</h3>
      <Prose text={story.narrative} />
      {story.acceptance_tests.length > 0 && (
        <>
          <h4>{t("gate.storyView.acceptanceTests")}</h4>
          <ol className="acceptance-list">
            {story.acceptance_tests.map((test, i) => (
              <li key={i}>{markdownInline(test)}</li>
            ))}
          </ol>
        </>
      )}
    </div>
  );
}

function PendingAgent({ agent }: { agent: Agent }) {
  const { t } = useTranslation("tickets");
  return (
    <div className="pending-agent">
      <div className="pending-agent-head">
        <strong>{agent.name}</strong>
        <span className="muted">@{agent.slug}</span>
      </div>
      <Prose text={agent.purpose} />
      <dl className="kv">
        <dt>{t("gate.pendingAgent.role")}</dt>
        <dd>{agent.role}</dd>
        <dt>{t("gate.pendingAgent.model")}</dt>
        <dd className="mono">
          {agent.model}
          <span className="muted"> ({agent.provider})</span>
        </dd>
        <dt>{t("gate.pendingAgent.tools")}</dt>
        <dd className="chips">
          {agent.tools.length === 0 ? <span className="muted">{t("gate.pendingAgent.none")}</span> : agent.tools.map((tool) => <Chip key={tool}>{tool}</Chip>)}
        </dd>
        {agent.skills.length > 0 && (
          <>
            <dt>{t("gate.pendingAgent.skills")}</dt>
            <dd className="chips">
              {agent.skills.map((s) => (
                <Chip key={s}>{s}</Chip>
              ))}
            </dd>
          </>
        )}
      </dl>
      <details className="disclosure">
        <summary>{t("gate.pendingAgent.instructions")}</summary>
        <pre className="pre">{agent.instructions || t("gate.pendingAgent.noInstructions")}</pre>
      </details>
    </div>
  );
}

function PlanTasks({ tasks }: { tasks: Task[] }) {
  const { t: tr } = useTranslation("tickets");
  if (tasks.length === 0) return <Empty title={tr("gate.plan.noTasks")} />;
  return (
    <ol className="plan-tasks">
      {tasks.map((t) => (
        <li key={t.id}>
          <div className="plan-task-head">
            <span className="task-key">{t.key}</span>
            <strong>{t.title}</strong>
          </div>
          <div className="plan-task-meta muted small">
            <span>@{t.agent_slug}</span>
            <span>{t.model ?? t.model_tier}</span>
            <span>
              {t.depends_on.length > 0 ? tr("gate.plan.after", { keys: t.depends_on.join(", ") }) : tr("gate.plan.noDependencies")}
            </span>
            <TaskWaits task={t} />
          </div>
          {(t.description || t.acceptance) && (
            <details className="disclosure">
              <summary>{tr("gate.plan.details")}</summary>
              {t.description && <Prose text={t.description} />}
              {t.acceptance && (
                <>
                  <h4>{tr("gate.plan.acceptance")}</h4>
                  <Prose text={t.acceptance} />
                </>
              )}
            </details>
          )}
        </li>
      ))}
    </ol>
  );
}

/** Tasks of other tickets this task waits for, each linking to its ticket. */
export function TaskWaits({ task }: { task: Task }) {
  const { t } = useTranslation("tickets");
  if (task.waits_for.length === 0) return null;
  return (
    <span>
      {t("gate.waits.label")}{" "}
      {task.waits_for.map((w, i) => (
        <span key={w.ref}>
          {i > 0 && ", "}
          {w.ticket_id ? (
            <Link to={`/tickets/${w.ticket_id}`} title={w.title}>
              {w.ref}
            </Link>
          ) : (
            w.ref
          )}{" "}
          ({w.status === "gone" ? t("gate.waits.noLongerPlanned") : w.status})
        </span>
      ))}
    </span>
  );
}

/** Where the planner found this ticket touching the same ground as others. */
export function Overlaps({ ticket }: { ticket: TicketDetail }) {
  const { t } = useTranslation("tickets");
  const list = ticket.overlaps ?? [];
  if (list.length === 0) return null;
  return (
    <div className="overlaps">
      <h4>{t("gate.overlaps")}</h4>
      <ul>
        {list.map((o) => (
          <li key={o.ticket_number}>
            {o.ticket_id ? (
              <Link to={`/tickets/${o.ticket_id}`}>
                #{o.ticket_number} {o.title}
              </Link>
            ) : (
              <span>#{o.ticket_number}</span>
            )}
            <Prose text={o.note} />
          </li>
        ))}
      </ul>
    </div>
  );
}

function AcceptanceGate({ ticket, onReviewed }: Props) {
  const { t } = useTranslation("tickets");
  const tests = ticket.story?.acceptance_tests ?? [];
  // The server says which tests an agent already verified. Without a check, every test is the user's.
  const checks = ticket.acceptance_checks;
  const rows = tests.map((test, i) => ({ i, test, result: checks?.[i]?.result, evidence: checks?.[i]?.evidence ?? "" }));
  const mine = rows.filter((r) => r.result !== "pass");
  const verified = rows.filter((r) => r.result === "pass");
  const failed = mine.filter((r) => r.result === "fail").length;

  const [checked, setChecked] = useState<Record<number, boolean>>({});
  const testsKey = tests.join("\u0000") + "\u0001" + (checks ?? []).map((c) => c.result).join(",");

  useEffect(() => {
    setChecked({});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ticket.id, testsKey]);

  const remaining = mine.filter((r) => !checked[r.i]).length;
  const list = useRef<HTMLUListElement>(null);

  let intro = t("gate.acceptance.intro");
  if (checks && mine.length === 0) {
    intro = t("gate.acceptance.introAllPassed", { count: tests.length });
  } else if (checks) {
    const counts = { passed: verified.length, total: tests.length, failed };
    intro = failed > 0 ? t("gate.acceptance.introPartialFailed", counts) : t("gate.acceptance.introPartial", counts);
  }

  return (
    <Gate
      ticket={ticket}
      onReviewed={onReviewed}
      title={t("gate.acceptance.title")}
      intro={intro}
      approveLabel={t("gate.acceptance.approve")}
      commentHint={t("gate.acceptance.commentHint")}
      approveMissing={remaining > 0 ? t("gate.acceptance.tickFirst", { count: remaining }) : undefined}
      approveHint={t("gate.acceptance.stillToConfirm", { remaining, total: mine.length })}
      approveField={() => list.current?.querySelector<HTMLInputElement>("input[type=checkbox]:not(:checked)") ?? null}
    >
      {ticket.story && (
        <div className="story">
          <h3>{ticket.story.title}</h3>
        </div>
      )}
      {tests.length === 0 && <p className="muted">{t("gate.acceptance.noTests")}</p>}
      {mine.length > 0 && (
        <>
          {checks && <h4 className="checklist-title">{t("gate.acceptance.forYou")}</h4>}
          <ul className="checklist" ref={list}>
            {mine.map((r) => (
              <li key={r.i}>
                <label>
                  <input
                    type="checkbox"
                    checked={checked[r.i] === true}
                    onChange={(e) => setChecked((prev) => ({ ...prev, [r.i]: e.target.checked }))}
                  />
                  <span>
                    {r.test}
                    {r.result === "fail" && (
                      <span className="check-note danger">
                        <strong>{t("gate.acceptance.checkFailed")}</strong> {r.evidence}
                      </span>
                    )}
                    {r.result === "cannot_check" && r.evidence && (
                      <span className="check-note muted">
                        <strong>{t("gate.acceptance.whyNeedsYou")}</strong> {r.evidence}
                      </span>
                    )}
                  </span>
                </label>
              </li>
            ))}
          </ul>
        </>
      )}
      {verified.length > 0 && (
        <details className="disclosure check-passed">
          <summary>
            {verified.length === tests.length
              ? t("gate.acceptance.verifiedAll", { count: tests.length })
              : t("gate.acceptance.verifiedSome", { count: verified.length })}
          </summary>
          <ul className="checklist">
            {verified.map((r) => (
              <li key={r.i}>
                <div className="check-row">
                  <span className="check-tick" aria-hidden="true">
                    <Icon name="check" size={14} />
                  </span>
                  <span>
                    {r.test}
                    {r.evidence && <span className="check-note muted">{r.evidence}</span>}
                  </span>
                </div>
              </li>
            ))}
          </ul>
        </details>
      )}
    </Gate>
  );
}
