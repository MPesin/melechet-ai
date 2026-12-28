import { useEffect, useId, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { api, errorMessage } from "../api/client";
import type {
  Agent,
  Schedule,
  ScheduleCreate,
  ScheduleKind,
  SchedulePreview,
  ScheduleUpdate,
  ScheduleWhen,
} from "../api/types";
import i18n, { locale } from "../i18n";
import { formatStart } from "../lib/format";
import { KINDS } from "../lib/schedules";
import { AgentName } from "./ScheduleBits";

/** The "Handled by" choice that asks for an agent that does not exist yet. */
export const NEW_AGENT = "+new";

/** The API's day codes, Monday first. */
const DAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;
const WEEKDAYS = ["mon", "tue", "wed", "thu", "fri"];
const EVERY_DAY: string[] = [...DAYS];

/**
 * A day's name in the active language, short ("Mon") or long ("Monday"). Only the
 * name is looked up here: 1 January 2024 is a known Monday, so day i of the list
 * is formatted from it. No schedule time is worked out in the browser.
 */
function dayName(i: number, width: "short" | "long"): string {
  return new Intl.DateTimeFormat(locale(), { weekday: width, timeZone: "UTC" }).format(Date.UTC(2024, 0, 1 + i));
}

/**
 * What the form holds while it is being filled in. Only what the user chose:
 * whether the times are allowed, what they read as and when they next fall
 * are the server's to say (see the preview).
 */
export type ScheduleDraft = {
  kind: ScheduleKind;
  /** Work: the slug of the agent that does each run. */
  workAgent: string;
  /** Briefing: the slug of the agent that writes it. */
  briefAgent: string;
  once: boolean;
  days: string[];
  onceDate: string;
  times: string[];
  allProjects: boolean;
  webSearch: boolean;
  maxRun: string;
  /** Work: the sites its runs may reach, as typed (commas, spaces or lines). */
  sites: string;
  monthly: string;
  /** The user typed a monthly limit, so switching kind leaves it alone. */
  monthlyTouched: boolean;
  name: string;
};

export function emptyDraft(): ScheduleDraft {
  return {
    kind: "work",
    workAgent: "builder",
    briefAgent: "manager",
    once: false,
    days: [...WEEKDAYS],
    onceDate: "",
    times: ["09:00"],
    allProjects: false,
    webSearch: false,
    maxRun: "3",
    sites: "",
    monthly: "25",
    monthlyTouched: false,
    name: "",
  };
}

export function draftFromSchedule(s: Schedule): ScheduleDraft {
  return {
    kind: s.kind,
    workAgent: s.kind === "work" ? s.agent : "builder",
    briefAgent: s.kind === "briefing" ? s.agent : "manager",
    once: Boolean(s.once_date),
    days: [...s.days],
    onceDate: s.once_date ?? "",
    times: s.times.length > 0 ? [...s.times] : [""],
    allProjects: s.all_projects,
    webSearch: s.web_search,
    maxRun: s.max_run_usd ? String(s.max_run_usd) : "",
    sites: s.allowed_hosts.join(", "),
    monthly: s.monthly_usd ? String(s.monthly_usd) : "",
    monthlyTouched: true,
    name: s.name,
  };
}

function amount(text: string): number | undefined {
  if (text.trim() === "") return undefined;
  const n = Number(text);
  return Number.isFinite(n) ? n : undefined;
}

/** The sites as typed, one entry each; the server cleans them up. */
function sitesOf(text: string): string[] {
  return text.split(/[\s,]+/).filter((x) => x !== "");
}

/** The timetable as the API takes it. Rows the user left blank are not sent. */
export function whenOf(d: ScheduleDraft): ScheduleWhen {
  const times = d.times.filter((t) => t !== "");
  if (d.once) return { times, once_date: d.onceDate };
  return { times, days: DAYS.filter((id) => d.days.includes(id)) };
}

/** A field that must be filled in before sending is still blank. Says which. */
export function draftMissing(d: ScheduleDraft): string | undefined {
  if (d.once && d.onceDate === "") return i18n.t("schedules:form.missing.date");
  // The forms are noValidate, so a negative amount is caught here, not by the browser.
  if ((amount(d.monthly) ?? 0) < 0 || (amount(d.maxRun) ?? 0) < 0) return i18n.t("schedules:form.missing.negative");
  if (d.kind === "work") {
    if (d.workAgent === "") return i18n.t("schedules:form.missing.workAgent");
    if (amount(d.monthly) === undefined) return i18n.t("schedules:form.missing.monthlyLimit");
  }
  return undefined;
}

export function createBody(d: ScheduleDraft, instruction: string): ScheduleCreate {
  const body: ScheduleCreate = { ...whenOf(d), kind: d.kind, instruction };
  if (d.name.trim()) body.name = d.name.trim();
  const monthly = amount(d.monthly);
  if (d.kind === "briefing") {
    if (d.briefAgent) body.agent = d.briefAgent;
    body.all_projects = d.allProjects;
    body.web_search = d.webSearch;
    if (monthly !== undefined) body.monthly_usd = monthly;
  } else if (d.kind === "work") {
    if (d.workAgent) body.agent = d.workAgent;
    const perRun = amount(d.maxRun);
    if (perRun !== undefined) body.max_run_usd = perRun;
    if (monthly !== undefined) body.monthly_usd = monthly;
    body.allowed_hosts = sitesOf(d.sites);
  }
  return body;
}

/** Only what differs from the schedule as it stands. */
export function updateBody(d: ScheduleDraft, instruction: string, s: Schedule): ScheduleUpdate {
  const was = draftFromSchedule(s);
  const body: ScheduleUpdate = {};
  if (d.name.trim() && d.name.trim() !== s.name) body.name = d.name.trim();
  if (instruction !== s.instruction) body.instruction = instruction;
  const when = whenOf(d);
  if (JSON.stringify(when) !== JSON.stringify(whenOf(was))) {
    body.times = when.times;
    body.days = when.days ?? [];
    body.once_date = when.once_date ?? "";
  }
  if (d.kind === "briefing") {
    if (d.briefAgent !== was.briefAgent) body.agent = d.briefAgent;
    if (d.allProjects !== was.allProjects) body.all_projects = d.allProjects;
    if (d.webSearch !== was.webSearch) body.web_search = d.webSearch;
  }
  if (d.kind === "work") {
    if (d.workAgent !== was.workAgent) body.agent = d.workAgent;
    if (d.maxRun !== was.maxRun) body.max_run_usd = amount(d.maxRun) ?? 0;
    if (sitesOf(d.sites).join(",") !== s.allowed_hosts.join(",")) body.allowed_hosts = sitesOf(d.sites);
  }
  if (d.kind !== "reminder" && d.monthly !== was.monthly) body.monthly_usd = amount(d.monthly) ?? 0;
  return body;
}

// ---------- Building blocks ----------

/** One labelled row of the form. A group of controls is a fieldset. */
function Row({
  label,
  htmlFor,
  children,
}: {
  label: string;
  /** Set for a row with a single control, which the label then names. */
  htmlFor?: string;
  children: ReactNode;
}) {
  if (htmlFor) {
    return (
      <div className="sched-row">
        <label className="sched-label" htmlFor={htmlFor}>
          {label}
        </label>
        <div className="sched-body">{children}</div>
      </div>
    );
  }
  return (
    <fieldset className="sched-set">
      <legend className="sr-only">{label}</legend>
      <div className="sched-row">
        <div className="sched-label" aria-hidden="true">
          {label}
        </div>
        <div className="sched-body">{children}</div>
      </div>
    </fieldset>
  );
}

/**
 * A radio or checkbox drawn as a chip. The input itself covers the chip, so
 * it is what gets clicked, focused and announced; the chosen one also carries
 * a check mark.
 */
export function Choice({
  type,
  name,
  checked,
  onChange,
  variant = "chip",
  label,
  children,
}: {
  type: "radio" | "checkbox";
  name: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  variant?: "chip" | "day" | "card" | "seg";
  /** The accessible name, when the visible text is an abbreviation. */
  label?: string;
  children: ReactNode;
}) {
  return (
    <label className={`choice choice-${variant}`}>
      <input
        type={type}
        name={name}
        className="choice-input"
        checked={checked}
        aria-label={label}
        onChange={(e) => onChange(e.target.checked)}
      />
      <span className="choice-face">{children}</span>
    </label>
  );
}

/**
 * Who should do it: the team, one agent, or an agent still to be defined.
 * Shared by tickets created now and by schedules.
 */
export function HandledBy({
  label,
  value,
  onChange,
  newAgent,
  onNewAgent,
  agents,
  allowTeam,
  allowNew,
  subject,
  note,
}: {
  label?: string;
  /** "" for the team, NEW_AGENT, or a slug. */
  value: string;
  onChange: (value: string) => void;
  newAgent: string;
  onNewAgent: (text: string) => void;
  /** The agents on offer. */
  agents: readonly Agent[];
  allowTeam: boolean;
  allowNew: boolean;
  /** What will use the new agent. */
  subject: "ticket" | "schedule";
  note?: string;
}) {
  const { t } = useTranslation("schedules");
  const id = useId();
  const slugs = agents.map((a) => a.slug);
  // An agent chosen earlier that is no longer on offer stays visible as the choice.
  if (value && value !== NEW_AGENT && !slugs.includes(value)) slugs.unshift(value);
  return (
    <Row label={label ?? t("form.handledBy.label")}>
      <div className="choices">
        {allowTeam && (
          <Choice type="radio" name={id} checked={value === ""} onChange={() => onChange("")}>
            {t("form.handledBy.team")}
          </Choice>
        )}
        {slugs.map((slug) => (
          <Choice key={slug} type="radio" name={id} checked={value === slug} onChange={() => onChange(slug)}>
            <AgentName slug={slug} />
          </Choice>
        ))}
        {allowNew && (
          <Choice type="radio" name={id} checked={value === NEW_AGENT} onChange={() => onChange(NEW_AGENT)}>
            {t("form.handledBy.newAgent")}
          </Choice>
        )}
      </div>
      {allowNew && value === NEW_AGENT && (
        <div className="new-agent">
          <label htmlFor={`${id}-new`} className="field-label">
            {t("form.handledBy.newAgentQuestion")}
          </label>
          <textarea
            id={`${id}-new`}
            rows={2}
            value={newAgent}
            onChange={(e) => onNewAgent(e.target.value)}
            aria-describedby={`${id}-new-note`}
          />
          <p className="field-hint" id={`${id}-new-note`}>
            {t(`form.handledBy.newAgentNote.${subject}`)}
          </p>
        </div>
      )}
      {note && <p className="field-hint">{note}</p>}
    </Row>
  );
}

// ---------- Preview ----------

type PreviewState = { key: string; data?: SchedulePreview; error?: string };

/** Ask the server what the timetable means, a moment after the user stops changing it. */
function usePreview(when: ScheduleWhen | undefined, timezone: string | undefined): PreviewState | undefined {
  const key = when ? JSON.stringify([when, timezone ?? ""]) : "";
  const [state, setState] = useState<PreviewState>();
  useEffect(() => {
    if (!key || !when) return;
    let live = true;
    const timer = window.setTimeout(() => {
      api.previewSchedule(timezone ? { ...when, timezone } : when).then(
        (data) => live && setState({ key, data }),
        (e: unknown) => live && setState({ key, error: errorMessage(e) }),
      );
    }, 350);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
    // `when` is fully described by `key`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  return key ? state : undefined;
}

function Preview({ draft, timezone }: { draft: ScheduleDraft; timezone: string | undefined }) {
  const { t } = useTranslation("schedules");
  const waitingForDate = draft.once && draft.onceDate === "";
  const state = usePreview(waitingForDate ? undefined : whenOf(draft), timezone);
  let body: ReactNode;
  if (waitingForDate) body = <span className="muted">{t("form.preview.chooseDate")}</span>;
  else if (!state) body = <span className="muted">{t("form.preview.checking")}</span>;
  else if (state.error) {
    body = (
      <span className="sched-preview-error">
        <span aria-hidden="true">! </span>
        {state.error}
      </span>
    );
  } else if (state.data) {
    const p = state.data;
    body = (
      <>
        <strong>{p.sentence}</strong>
        {p.upcoming.length > 0 && (
          <span className="muted">
            {" "}
            {t("form.preview.next", {
              list: p.upcoming.map((at) => formatStart(at, p.timezone)).join(t("form.preview.separator")),
            })}
          </span>
        )}
      </>
    );
  }
  return (
    <p className="sched-preview" role="status">
      {body}
    </p>
  );
}

// ---------- The fields ----------

/**
 * Everything a schedule is made of except its instruction, for creating one
 * and for editing one. In edit mode the kind is fixed, because the API does
 * not take it in an update.
 */
export function ScheduleFields({
  draft: d,
  onChange,
  agents,
  mode,
  timezone,
  timezoneNote,
}: {
  draft: ScheduleDraft;
  onChange: (patch: Partial<ScheduleDraft>) => void;
  agents: readonly Agent[];
  mode: "create" | "edit";
  /** Sent with the preview; leave out to use the user's own timezone. */
  timezone?: string;
  /** The line under the times that says whose clock they are on. */
  timezoneNote: string;
}) {
  const { t } = useTranslation("schedules");
  const id = useId();
  const live = agents.filter((a) => a.stage !== "retired");
  // A work run has nobody watching, so only approved agents are on offer.
  const implementers = live.filter((a) => a.role === "implementer" && a.approved);

  const setKind = (kind: ScheduleKind) =>
    onChange({ kind, ...(d.monthlyTouched ? {} : { monthly: kind === "work" ? "25" : "" }) });
  const setTime = (i: number, value: string) =>
    onChange({ times: d.times.map((time, j) => (j === i ? value : time)) });

  return (
    <>
      {mode === "create" && (
        <Row label={t("form.eachTime")}>
          <div className="choices choices-cards">
            {KINDS.map((k) => (
              <Choice
                key={k.id}
                type="radio"
                name={`${id}-kind`}
                variant="card"
                checked={d.kind === k.id}
                onChange={() => setKind(k.id)}
              >
                <strong>{k.choice}</strong>
                <span className="muted small">{k.explain}</span>
              </Choice>
            ))}
          </div>
        </Row>
      )}

      {d.kind === "work" && (
        <HandledBy
          value={d.workAgent}
          onChange={(workAgent) => onChange({ workAgent })}
          newAgent=""
          onNewAgent={() => undefined}
          agents={implementers}
          allowTeam={false}
          allowNew={false}
          subject="schedule"
          note={t("form.workNote")}
        />
      )}
      {d.kind === "briefing" && (
        <HandledBy
          value={d.briefAgent}
          onChange={(briefAgent) => onChange({ briefAgent })}
          newAgent=""
          onNewAgent={() => undefined}
          agents={live}
          allowTeam={false}
          allowNew={false}
          subject="schedule"
          note={t("form.briefingNote")}
        />
      )}

      {d.once ? (
        <Row label={t("form.date")} htmlFor={`${id}-date`}>
          <div className="sched-inline">
            <input
              id={`${id}-date`}
              type="date"
              className="sched-date"
              value={d.onceDate}
              onChange={(e) => onChange({ onceDate: e.target.value })}
            />
            <button type="button" className="link-btn" onClick={() => onChange({ once: false })}>
              {t("form.repeatOnDays")}
            </button>
          </div>
        </Row>
      ) : (
        <Row label={t("form.days")}>
          <div className="choices">
            {DAYS.map((day, i) => (
              <Choice
                key={day}
                type="checkbox"
                name={`${id}-day`}
                variant="day"
                label={dayName(i, "long")}
                checked={d.days.includes(day)}
                onChange={(on) => onChange({ days: on ? [...d.days, day] : d.days.filter((x) => x !== day) })}
              >
                {dayName(i, "short")}
              </Choice>
            ))}
          </div>
          <div className="sched-shortcuts">
            <button type="button" className="link-btn" onClick={() => onChange({ days: [...WEEKDAYS] })}>
              {t("form.weekdays")}
            </button>
            <span aria-hidden="true">·</span>
            <button type="button" className="link-btn" onClick={() => onChange({ days: [...EVERY_DAY] })}>
              {t("form.everyDay")}
            </button>
            <span aria-hidden="true">·</span>
            <button type="button" className="link-btn" onClick={() => onChange({ once: true })}>
              {t("form.onceOnDate")}
            </button>
          </div>
        </Row>
      )}

      <Row label={t("form.times")}>
        <div className="sched-inline">
          {d.times.map((time, i) => (
            <span className="sched-time" key={i}>
              <input
                type="time"
                value={time}
                aria-label={d.times.length > 1 ? t("form.timeOf", { n: i + 1, count: d.times.length }) : t("form.time")}
                onChange={(e) => setTime(i, e.target.value)}
              />
              {d.times.length > 1 && (
                <button
                  type="button"
                  className="btn btn-small btn-ghost"
                  aria-label={t("form.removeTime", { time: time || i + 1 })}
                  onClick={() => onChange({ times: d.times.filter((_, j) => j !== i) })}
                >
                  {t("form.remove")}
                </button>
              )}
            </span>
          ))}
          <button type="button" className="btn btn-small" onClick={() => onChange({ times: [...d.times, ""] })}>
            {t("form.addTime")}
          </button>
        </div>
        <p className="field-hint">
          {timezoneNote} {t("form.timesHint")}
        </p>
      </Row>

      <Preview draft={d} timezone={timezone} />

      {d.kind === "briefing" && (
        <Row label={t("form.itMay")}>
          <label className="check-line">
            <input
              type="checkbox"
              checked={d.allProjects}
              onChange={(e) => onChange({ allProjects: e.target.checked })}
            />
            <span>
              {t("form.coverAll")} <span className="muted">{t("form.coverAllHint")}</span>
            </span>
          </label>
          <label className="check-line">
            <input type="checkbox" checked={d.webSearch} onChange={(e) => onChange({ webSearch: e.target.checked })} />
            <span>{t("form.searchWeb")}</span>
          </label>
        </Row>
      )}

      {d.kind === "work" && (
        <Row label={t("form.sites")} htmlFor={`${id}-sites`}>
          <input
            id={`${id}-sites`}
            value={d.sites}
            placeholder={t("form.sitesPlaceholder")}
            aria-describedby={`${id}-sites-note`}
            onChange={(e) => onChange({ sites: e.target.value })}
          />
          <p className="field-hint" id={`${id}-sites-note`}>
            {t("form.sitesHint")}
          </p>
        </Row>
      )}

      {d.kind !== "reminder" && (
        <Row label={d.kind === "work" ? t("form.spendingLimits") : t("form.spendingLimit")}>
          <div className="sched-inline">
            {d.kind === "work" && (
              <label className="money">
                <span className="sr-only">{t("form.perRunLabel")}</span>
                <span aria-hidden="true">$</span>
                <input
                  type="number"
                  inputMode="decimal"
                  min="0"
                  step="any"
                  value={d.maxRun}
                  onChange={(e) => onChange({ maxRun: e.target.value })}
                />
                <span className="muted" aria-hidden="true">
                  {t("form.perRun")}
                </span>
              </label>
            )}
            <label className="money">
              <span className="sr-only">
                {d.kind === "work" ? t("form.perMonthLabel") : t("form.perMonthLabelOptional")}
              </span>
              <span aria-hidden="true">$</span>
              <input
                type="number"
                inputMode="decimal"
                min="0"
                step="any"
                required={d.kind === "work"}
                placeholder={d.kind === "work" ? undefined : t("form.none")}
                value={d.monthly}
                onChange={(e) => onChange({ monthly: e.target.value, monthlyTouched: true })}
              />
              <span className="muted" aria-hidden="true">
                {t("form.perMonth")}
              </span>
            </label>
          </div>
          <p className="field-hint">
            {d.kind === "work"
              ? t("form.workLimitHint")
              : t("form.optionalLimitHint")}
          </p>
        </Row>
      )}

      <Row label={t("form.name")} htmlFor={`${id}-name`}>
        <input
          id={`${id}-name`}
          value={d.name}
          placeholder={mode === "create" ? t("form.namePlaceholder") : undefined}
          onChange={(e) => onChange({ name: e.target.value })}
        />
      </Row>
    </>
  );
}
