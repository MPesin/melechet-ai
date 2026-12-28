import type { ParseKeys } from "i18next";
import type { Schedule, ScheduleKind, ScheduleRun } from "../api/types";
import i18n from "../i18n";

export type Tone = "neutral" | "active" | "attention" | "success" | "danger" | "warning";

// The words below are looked up when read (getters and functions), so they follow
// the active language rather than the one at module load.

/** The three kinds, as the create form offers them. */
export const KINDS: readonly { id: ScheduleKind; choice: string; explain: string }[] = (
  ["reminder", "briefing", "work"] as const
).map((id) => ({
  id,
  get choice() {
    return i18n.t(`scheduleKind.choice.${id}`);
  },
  get explain() {
    return i18n.t(`scheduleKind.explain.${id}`);
  },
}));

function byKind(group: "noun" | "does"): Record<ScheduleKind, string> {
  return {
    get reminder() {
      return i18n.t(`scheduleKind.${group}.reminder`);
    },
    get briefing() {
      return i18n.t(`scheduleKind.${group}.briefing`);
    },
    get work() {
      return i18n.t(`scheduleKind.${group}.work`);
    },
  };
}

/** One word for a table column. */
export const KIND_NOUN: Record<ScheduleKind, string> = byKind("noun");

/** What it does at each start, as the start of a sentence. */
export const KIND_DOES: Record<ScheduleKind, string> = byKind("does");

const STATES: Record<Schedule["state"], { tone: Tone; label: ParseKeys }> = {
  active: { tone: "success", label: "scheduleState.active" },
  paused: { tone: "warning", label: "scheduleState.paused" },
  ended: { tone: "neutral", label: "scheduleState.ended" },
};

export function scheduleState(state: Schedule["state"]): { tone: Tone; label: string } {
  const s = STATES[state] as (typeof STATES)[Schedule["state"]] | undefined;
  return s ? { tone: s.tone, label: i18n.t(s.label) } : { tone: "neutral", label: state };
}

const OUTCOMES: Record<ScheduleRun["status"], { tone: Tone }> = {
  started: { tone: "active" },
  waiting: { tone: "attention" },
  finished: { tone: "success" },
  sent: { tone: "success" },
  failed: { tone: "danger" },
  skipped: { tone: "neutral" },
  missed: { tone: "warning" },
  cancelled: { tone: "neutral" },
};

/** The tone and plain words for how one start of a schedule went, or where a work run stands. */
/** `label` stands alone ("Waiting for you"); `inline` is the same words inside a sentence ("waiting for you"). */
export function runOutcome(
  status: ScheduleRun["status"],
  step?: ScheduleRun["step"],
): { tone: Tone; label: string; inline: string } {
  if (status === "started" && step) {
    return { tone: "active", label: i18n.t(`scheduleRunStep.${step}`), inline: i18n.t(`scheduleRunStepInline.${step}`) };
  }
  const o = OUTCOMES[status] as (typeof OUTCOMES)[ScheduleRun["status"]] | undefined;
  return o
    ? { tone: o.tone, label: i18n.t(`scheduleRunOutcome.${status}`), inline: i18n.t(`scheduleRunOutcomeInline.${status}`) }
    : { tone: "neutral", label: status, inline: status };
}

/** The next start the server announced, if any. The timetable itself is never worked out here. */
export function nextStart(s: Pick<Schedule, "state" | "next_at" | "upcoming">): string | undefined {
  if (s.state !== "active") return undefined;
  return s.next_at ?? s.upcoming[0];
}
