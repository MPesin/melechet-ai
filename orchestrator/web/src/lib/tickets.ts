import type { ParseKeys } from "i18next";
import type { Run, Task, Ticket } from "../api/types";
import i18n from "../i18n";
import { humanize } from "./format";

/** Words for every known status code (tickets, tasks, runs, agents, proposals). */
const STATUS_LABELS: Record<string, ParseKeys> = {
  pending: "status.pending",
  queued: "status.queued",
  ready: "status.ready",
  cancelled: "status.cancelled",
  retired: "status.retired",
  provisioning: "status.provisioning",
  intake: "status.intake",
  planning: "status.planning",
  in_progress: "status.inProgress",
  implementing: "status.implementing",
  reviewing: "status.reviewing",
  security_review: "status.securityReview",
  integrating: "status.integrating",
  running: "status.running",
  working: "status.working",
  story_review: "status.storyReview",
  agent_review: "status.agentReview",
  plan_review: "status.planReview",
  acceptance: "status.acceptance",
  paused: "status.paused",
  done: "status.done",
  succeeded: "status.succeeded",
  production: "status.production",
  failed: "status.failed",
  stuck: "status.stuck",
  testing: "status.testing",
  review: "status.review",
  proposed: "status.proposed",
  dropped: "status.dropped",
  waiting: "status.waiting",
  next: "status.next",
  open: "status.open",
};

/** A status code in words; unknown codes are humanized. Usable outside components. */
export function statusLabel(status: string): string {
  const key = Object.hasOwn(STATUS_LABELS, status) ? STATUS_LABELS[status] : undefined;
  return key ? i18n.t(key) : humanize(status);
}

export type TicketGroupId = "needs" | "working" | "finished" | "cancelled";

export type TicketGroup = { id: TicketGroupId; label: string; tickets: Ticket[] };

const LABELS: Record<TicketGroupId, ParseKeys> = {
  needs: "ticketGroup.needs",
  working: "ticketGroup.working",
  finished: "ticketGroup.finished",
  cancelled: "ticketGroup.cancelled",
};

/** The queue the server put the ticket in; the rule lives in the API, not here. */
export function ticketGroup(t: Pick<Ticket, "queue">): TicketGroupId {
  return t.queue === "working" || t.queue === "finished" || t.queue === "cancelled" ? t.queue : "needs";
}

/**
 * Split a project's tickets into the four queues, in display order.
 * Open work is listed newest request first; finished work by when it ended.
 */
export function groupTickets(tickets: readonly Ticket[]): TicketGroup[] {
  const buckets: Record<TicketGroupId, Ticket[]> = { needs: [], working: [], finished: [], cancelled: [] };
  for (const t of tickets) buckets[ticketGroup(t)].push(t);
  buckets.needs.sort((a, b) => b.number - a.number);
  buckets.working.sort((a, b) => b.number - a.number);
  for (const done of [buckets.finished, buckets.cancelled])
    done.sort((a, b) => b.updated_at.localeCompare(a.updated_at) || b.number - a.number);
  return (["needs", "working", "finished", "cancelled"] as const).map((id) => ({
    id,
    label: i18n.t(LABELS[id]),
    tickets: buckets[id],
  }));
}

/** What the ticket is waiting on, in words: "Paused" wins over the pipeline status. */
export function ticketStateKey(t: Pick<Ticket, "status" | "phase">): string {
  return t.phase === "paused" ? "paused" : t.status;
}

export function taskPath(ticketId: string, key: string): string {
  return `/tickets/${ticketId}/tasks/${encodeURIComponent(key)}`;
}

/** Where a run is shown: with its task, in the ticket's history, or on its schedule run. */
export function runPath(r: Pick<Run, "id" | "ticket_id" | "schedule_run_id" | "task_key">): string {
  if (!r.ticket_id) return r.schedule_run_id ? `/schedule-runs/${r.schedule_run_id}?run=${r.id}` : "/schedules";
  const base = r.task_key ? taskPath(r.ticket_id, r.task_key) : `/tickets/${r.ticket_id}/history`;
  return `${base}?run=${r.id}`;
}

const PURPOSES = [
  "intake",
  "plan",
  "create_agent",
  "implement",
  "review",
  "security",
  "integrate",
  "accept",
  "report",
  "answer",
] as const satisfies readonly Run["purpose"][];

/** A run's purpose as a label: "Implement", "Create agent". Unknown codes are humanized. */
export function purposeLabel(purpose: string): string {
  return (PURPOSES as readonly string[]).includes(purpose)
    ? i18n.t(`runPurpose.${purpose as (typeof PURPOSES)[number]}`)
    : humanize(purpose);
}

const DOING: Record<string, ParseKeys> = {
  intake: "doing.intake",
  plan: "doing.plan",
  create_agent: "doing.createAgent",
  implement: "doing.implement",
  review: "doing.review",
  security: "doing.security",
  integrate: "doing.integrate",
  report: "doing.report",
  accept: "doing.accept",
  answer: "doing.answer",
};

/** A run's purpose as what the agent is doing: "implementing", "reviewing". */
export function doing(purpose: string): string {
  const key = Object.hasOwn(DOING, purpose) ? DOING[purpose] : undefined;
  return key ? i18n.t(key) : purpose.replace(/_/g, " ");
}

const TASK_WORDS: Record<Task["status"], ParseKeys> = {
  pending: "taskStatus.pending",
  ready: "taskStatus.ready",
  implementing: "taskStatus.implementing",
  reviewing: "taskStatus.reviewing",
  security_review: "taskStatus.securityReview",
  integrating: "taskStatus.integrating",
  done: "taskStatus.done",
  failed: "taskStatus.failed",
  cancelled: "taskStatus.cancelled",
};

/** The one thing worth saying about a task in a list: who is on it, or what it waits for. */
export function taskFact(t: Task, ticketId: string): string {
  if (t.active_run) {
    const facts = { agent: t.active_run.agent_slug, doing: doing(t.active_run.purpose) };
    return t.review_rounds > 0
      ? i18n.t("taskFact.agentDoingRound", { ...facts, round: t.review_rounds + 1 })
      : i18n.t("taskFact.agentDoing", facts);
  }
  if (t.blocked_by.length > 0) {
    const list = t.blocked_by.map((b) => (b.ticket_id === ticketId ? b.key : b.ref)).join(", ");
    return i18n.t("taskFact.waitingOn", { list });
  }
  const key = TASK_WORDS[t.status] as ParseKeys | undefined;
  return key ? i18n.t(key) : t.status;
}
