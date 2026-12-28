import { useEffect, useRef, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link, useLocation, useParams } from "react-router-dom";
import { api } from "../api/client";
import type { Agent, Member, Project, ProjectUpdate, Schedule, ScheduleKind, Ticket, TicketCreate } from "../api/types";
import { CodeSection } from "../components/CodeSection";
import { BriefsSection } from "../components/Briefs";
import { useConfirm } from "../components/Confirm";
import { InvitesList } from "../components/Accounts";
import { ProjectSharesSection } from "../components/Sharing";
import { useDeclareProject, useProjectScope } from "../components/ProjectScope";
import {
  Choice,
  createBody,
  draftMissing,
  emptyDraft,
  HandledBy,
  NEW_AGENT,
  ScheduleFields,
} from "../components/ScheduleForm";
import {
  BudgetBar,
  Chip,
  Empty,
  ErrorNote,
  Field,
  InfoTip,
  Loading,
  MissingNote,
  Money,
  Prose,
  RelTime,
  RepeatMark,
  StatusBadge,
} from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useAction, useMissing } from "../hooks/util";
import { displayTimeZone } from "../lib/format";
import { groupTickets } from "../lib/tickets";
import { Icon } from "../components/icons";

/** Sections the sidebar links to as /projects/:id#<anchor>. */
const ANCHORS = ["overview", "new", "briefs", "memory", "members", "shared", "settings"];

export function ProjectPage() {
  const { t } = useTranslation(["projects", "common"]);
  const { id = "" } = useParams();
  const location = useLocation();
  // The project and its tickets are loaded and kept live by the layout, which
  // shares them with the sidebar. Until it has caught up with this page's id
  // (one render after mounting) there is nothing of ours to show.
  useDeclareProject(id);
  const scope = useProjectScope();
  const mine = scope.projectId === id;
  const p = mine ? scope.project : undefined;
  const tickets = mine ? scope.tickets : undefined;

  // Arriving at (or clicking) a section link: bring the section into view once
  // the page has rendered, opening Settings and focusing the request box.
  // A link to one brief (#brief-<id>) waits until the briefs have loaded.
  const loaded = p !== undefined;
  const briefsLoaded = mine && scope.briefs !== undefined;
  // Everything after the request box sits below the tickets, so wait for them.
  const ticketsSettled = mine && (scope.tickets !== undefined || scope.ticketsError !== undefined);
  useEffect(() => {
    if (!loaded) return;
    const anchor = location.hash.slice(1);
    if (!ANCHORS.includes(anchor) && !(briefsLoaded && anchor.startsWith("brief-"))) return;
    if (!ticketsSettled && anchor !== "overview" && anchor !== "new") return;
    const el = document.getElementById(anchor);
    if (!el) return;
    if (anchor === "settings") {
      const details = el.querySelector("details");
      if (details) details.open = true;
    }
    el.scrollIntoView({ block: "start" });
    if (anchor === "new") el.querySelector("textarea")?.focus({ preventScroll: true });
    if (anchor === "settings") el.querySelector("summary")?.focus({ preventScroll: true });
  }, [loaded, ticketsSettled, briefsLoaded, location.key, location.hash]);

  if (!p) {
    if (!mine || scope.projectLoading) return <Loading />;
    return (
      <div className="page">
        <ErrorNote message={scope.projectError ?? t("page.notFound")} onRetry={scope.reload} />
        <Link to="/">{t("page.backToProjects")}</Link>
      </div>
    );
  }
  const groups = groupTickets(tickets ?? []).filter((g) => g.tickets.length > 0);

  return (
    <div className="page anchor" id="overview">
      <nav className="crumbs" aria-label={t("common:nav.breadcrumb")}>
        <Link to="/">{t("common:nav.projects")}</Link>
        <span aria-hidden="true">/</span>
        <span>{p.name}</span>
      </nav>
      <div className="page-head page-head-stack">
        <div>
          <h1>{p.name}</h1>
          {p.description && <Prose text={p.description} className="muted" />}
        </div>
        <div className="project-budget">
          <BudgetBar spent={p.spent_usd} budget={p.budget_usd} />
        </div>
      </div>
      {scope.projectError && <ErrorNote message={scope.projectError} />}

      <RequestBox
        key={id}
        projectId={id}
        agents={scope.agents}
        onCreated={scope.addTicket}
        onScheduled={scope.refresh}
      />

      <section className="section">
        <h2>{t("page.tickets")}</h2>
        {!tickets && scope.ticketsLoading && <Loading />}
        {scope.ticketsError && <ErrorNote message={scope.ticketsError} onRetry={scope.reload} />}
        {tickets && tickets.length === 0 && (
          <Empty title={t("page.noTicketsTitle")}>{t("page.noTicketsBody")}</Empty>
        )}
        {groups.map((g) => (
          <section key={g.id} className="ticket-group" aria-labelledby={`tickets-${g.id}`}>
            <h3 className="queue-heading" id={`tickets-${g.id}`}>
              {g.label}
              <span className={`queue-count num${g.id === "needs" ? " queue-count-needs" : ""}`}>
                {g.tickets.length}
              </span>
            </h3>
            <ul className="rows">
              {g.tickets.map((tk) => (
                <li key={tk.id}>
                  <Link to={`/tickets/${tk.id}`} className="row row-link ticket-row">
                    <span className="ticket-num num">
                      {tk.schedule_id && <RepeatMark />}#{tk.number}
                    </span>
                    <span className="ticket-main">
                      <span className="ticket-title">{tk.title || tk.request}</span>
                      {tk.paused_reason && <span className="inline-warning">{t("page.paused", { reason: tk.paused_reason })}</span>}
                      {tk.status === "failed" && tk.error && <span className="inline-danger">{tk.error}</span>}
                    </span>
                    <span className="ticket-side">
                      <StatusBadge status={tk.status} />
                      <span className="muted small">
                        <Money value={tk.cost_usd} /> · <RelTime ts={tk.updated_at} />
                      </span>
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </section>

      <BriefsSection projectId={id} />

      <CodeSection projectId={id} />
      <MemorySection projectId={id} />
      <MembersSection project={p} />
      {p.role === "owner" && <ProjectSharesSection projectId={id} />}
      {p.role === "owner" ? (
        <SettingsSection project={p} onSaved={scope.setProject} />
      ) : (
        <section className="section anchor" id="settings">
          <h2>{t("settings.title")}</h2>
          <p className="muted section-hint">{t("settings.ownerOnly")}</p>
        </section>
      )}
    </div>
  );
}

type Created = { kind: "ticket"; ticket: Ticket } | { kind: "schedule"; schedule: Schedule };

const REQUEST_PLACEHOLDER = {
  reminder: "request.placeholder.reminder",
  briefing: "request.placeholder.briefing",
  work: "request.placeholder.work",
} as const satisfies Record<ScheduleKind, string>;

/**
 * Where work is asked for: a ticket now, or a schedule that starts at set
 * times. Both use the same text, and the same choice of who handles it.
 */
function RequestBox({
  projectId,
  agents,
  onCreated,
  onScheduled,
}: {
  projectId: string;
  agents: readonly Agent[];
  onCreated: (t: Ticket) => void;
  onScheduled: () => void;
}) {
  const { t } = useTranslation("projects");
  const act = useAction();
  const [text, setText] = useState("");
  const [mode, setMode] = useState<"now" | "schedule">("now");
  // The writing tips are one line until the box is first used. They then stay
  // open unless the person folds them: closing on blur would move the button
  // away from under the click that caused it.
  const [tipsOpen, setTipsOpen] = useState<boolean>();
  const [nowAgent, setNowAgent] = useState("");
  const [nowNewAgent, setNowNewAgent] = useState("");
  const [draft, setDraft] = useState(emptyDraft);
  const [submitted, setSubmitted] = useState<Created>();
  const input = useRef<HTMLTextAreaElement>(null);
  const timezone = displayTimeZone();

  const implementers = agents.filter((a) => a.role === "implementer" && a.stage !== "retired");
  const missing =
    mode === "schedule"
      ? draftMissing(draft)
      : nowAgent === NEW_AGENT && nowNewAgent.trim() === ""
        ? t("request.newAgentMissing")
        : undefined;
  const reason = text.trim() === "" ? t("request.textMissing") : missing;
  const need = useMissing(reason);

  // Stay here after submitting so several requests can be filed in a row.
  const submit = async (e?: FormEvent) => {
    e?.preventDefault();
    if (act.busy || !need.check(text.trim() === "" ? input.current : undefined)) return;
    need.reset();
    const sent = text;
    if (mode === "schedule") {
      const schedule = await act.run(() => api.createSchedule(projectId, createBody(draft, sent.trim())));
      if (!schedule) return;
      onScheduled();
      setSubmitted({ kind: "schedule", schedule });
      setDraft(emptyDraft());
    } else {
      const body: TicketCreate = { request: sent.trim() };
      if (nowAgent === NEW_AGENT) body.new_agent = nowNewAgent.trim();
      else if (nowAgent) body.agent = nowAgent;
      const ticket = await act.run(() => api.createTicket(projectId, body));
      if (!ticket) return;
      onCreated(ticket);
      setSubmitted({ kind: "ticket", ticket });
      setNowAgent("");
      setNowNewAgent("");
    }
    // Keep anything typed while the request was in flight.
    setText((cur) => (cur === sent ? "" : cur));
    input.current?.focus();
  };

  return (
    // noValidate: useMissing says what is missing, not the browser's popups.
    <form className="card request-box anchor" id="new" noValidate onSubmit={(e) => void submit(e)}>
      <div className="request-head">
        <label htmlFor="request" className="request-label">
          {t("request.label")}
        </label>
        <fieldset className="sched-set">
          <legend className="sr-only">{t("request.when")}</legend>
          <div className="seg-switch">
            <Choice type="radio" name="request-when" variant="seg" checked={mode === "now"} onChange={() => setMode("now")}>
              {t("request.now")}
            </Choice>
            <Choice
              type="radio"
              name="request-when"
              variant="seg"
              checked={mode === "schedule"}
              onChange={() => setMode("schedule")}
            >
              {t("request.onSchedule")}
            </Choice>
          </div>
        </fieldset>
      </div>
      <textarea
        id="request"
        rows={mode === "now" ? 3 : 4}
        placeholder={
          mode === "schedule"
            ? t(REQUEST_PLACEHOLDER[draft.kind])
            : t("request.placeholderNow")
        }
        aria-describedby={mode === "now" ? "request-hints" : undefined}
        ref={input}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onFocus={() => setTipsOpen((v) => v ?? true)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void submit();
        }}
      />
      {mode === "now" && (
        <details
          className="request-hints"
          open={tipsOpen ?? false}
          onToggle={(e) => {
            const open = e.currentTarget.open;
            setTipsOpen((v) => (open === (v ?? false) ? v : open));
          }}
        >
          <summary>{t("request.hints.title")}</summary>
          <ul id="request-hints">
            <li>{t("request.hints.problem")}</li>
            <li>{t("request.hints.who")}</li>
            <li>{t("request.hints.done")}</li>
            <li>{t("request.hints.limits")}</li>
          </ul>
          <span>
            {t("request.hints.how")}
            <InfoTip topic={t("request.hints.whyTopic")}>{t("request.hints.why")}</InfoTip>
          </span>
        </details>
      )}
      {mode === "now" ? (
        <HandledBy
          value={nowAgent}
          onChange={setNowAgent}
          newAgent={nowNewAgent}
          onNewAgent={setNowNewAgent}
          agents={implementers}
          allowTeam
          allowNew
          subject="ticket"
          note={nowAgent && t("request.handledByNote")}
        />
      ) : (
        <ScheduleFields
          draft={draft}
          onChange={(patch) => setDraft((prev) => ({ ...prev, ...patch }))}
          agents={agents}
          mode="create"
          timezoneNote={t("request.timezoneNote", { timezone: timezone.replace(/_/g, " ") })}
        />
      )}
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary" disabled={act.busy}>
          {mode === "schedule"
            ? act.busy
              ? t("request.creating")
              : t("request.createSchedule")
            : act.busy
              ? t("request.creating")
              : t("request.createTicket")}
        </button>
        <MissingNote note={need.note ?? (text.trim() !== "" ? missing : undefined)} id={need.id} />
        <span className="request-confirm" role="status">
          {submitted && !act.busy && !act.error && submitted.kind === "ticket" && (
            <>
              <Icon name="check" size={14} />{" "}
              <Trans
                t={t}
                i18nKey="request.ticketCreated"
                values={{ number: submitted.ticket.number }}
                components={{ open: <Link to={`/tickets/${submitted.ticket.id}`} /> }}
              />
            </>
          )}
          {submitted && !act.busy && !act.error && submitted.kind === "schedule" && (
            <>
              <Icon name="check" size={14} />{" "}
              <Trans
                t={t}
                i18nKey="request.scheduleCreated"
                values={{ name: submitted.schedule.name, sentence: submitted.schedule.sentence }}
                components={{ open: <Link to={`/schedules/${submitted.schedule.id}`} /> }}
              />
            </>
          )}
        </span>
      </div>
    </form>
  );
}

function MemorySection({ projectId }: { projectId: string }) {
  const { t } = useTranslation(["projects", "common"]);
  const q = useQuery(() => api.listMemory(projectId), [projectId]);
  const act = useAction();
  const confirm = useConfirm();
  const [text, setText] = useState("");
  const input = useRef<HTMLTextAreaElement>(null);
  const need = useMissing(text.trim() === "" ? t("memory.missing") : undefined);
  const entries = q.data ?? [];

  const add = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(input.current)) return;
    const body = text.trim();
    const entry = await act.run(() => api.addMemory(projectId, body));
    if (entry) {
      setText("");
      q.setData((prev) => [...(prev ?? []).filter((m) => m.id !== entry.id), entry]);
    }
  };

  const remove = async (memoryId: string) => {
    if (!(await confirm({
      title: t("memory.confirmDelete.title"),
      body: t("memory.confirmDelete.body"),
      action: t("memory.confirmDelete.action"),
      cancel: t("memory.confirmDelete.cancel"),
      danger: true,
    }))) return;
    const ok = await act.run(async () => {
      await api.deleteMemory(projectId, memoryId);
      return true;
    });
    if (ok) q.setData((prev) => prev?.filter((m) => m.id !== memoryId));
  };

  return (
    <section className="section anchor" id="memory">
      <h2>
        {t("memory.title")}
        <InfoTip topic={t("memory.title")}>{t("memory.hint")}</InfoTip>
      </h2>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && entries.length === 0 && <Empty title={t("memory.emptyTitle")} />}
      <ul className="rows">
        {entries.map((m) => (
          <li key={m.id} className="row memory-row">
            <div className="memory-main">
              <MemoryBody body={m.body} />
              <div className="muted small">
                <Chip>{m.source === "agent" ? t("memory.addedByAgent") : t("memory.addedByYou")}</Chip> <RelTime ts={m.created_at} />
              </div>
            </div>
            <button
              type="button"
              className="btn btn-small btn-ghost btn-danger-text"
              disabled={act.busy}
              onClick={() => void remove(m.id)}
              aria-label={t("memory.deleteLabel")}
            >
              {t("common:actions.delete")}
            </button>
          </li>
        ))}
      </ul>
      <form className="inline-form" noValidate onSubmit={(e) => void add(e)}>
        <textarea
          ref={input}
          rows={2}
          placeholder={t("memory.placeholder")}
          aria-label={t("memory.newLabel")}
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <button type="submit" className="btn" disabled={act.busy}>
          {t("memory.add")}
        </button>
      </form>
      <MissingNote note={need.note} id={need.id} />
      {act.error && <ErrorNote message={act.error} />}
    </section>
  );
}

/** Who can open the project. The owner adds and removes people; a member can leave. */
function MembersSection({ project }: { project: Project }) {
  const { t } = useTranslation(["projects", "common"]);
  const q = useQuery(() => api.listMembers(project.id), [project.id]);
  const me = useQuery(() => api.me(), []);
  const act = useAction();
  const confirm = useConfirm();
  const members = q.data ?? [];
  const owner = project.role === "owner";

  const remove = async (m: Member) => {
    const leaving = m.user_id === me.data?.id;
    const name = m.name || m.email;
    const sure = await confirm(
      leaving
        ? {
          title: t("members.confirmLeave.title"),
          body: t("members.confirmLeave.body"),
          action: t("members.confirmLeave.action"),
          cancel: t("members.confirmLeave.cancel"),
          danger: true,
        }
        : {
          title: t("members.confirmRemove.title", { name }),
          body: t("members.confirmRemove.body"),
          action: t("members.confirmRemove.action"),
          danger: true,
        },
    );
    if (!sure) return;
    const ok = await act.run(async () => {
      await api.removeMember(project.id, m.user_id);
      return true;
    });
    if (!ok) return;
    if (leaving) window.location.assign("/");
    else q.setData((prev) => prev?.filter((x) => x.user_id !== m.user_id));
  };

  return (
    <section className="section anchor" id="members">
      <h2>{t("members.title")}</h2>
      <p className="muted section-hint">{owner ? t("members.hintOwner") : t("members.hintMember")}</p>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      <ul className="rows">
        {members.map((m) => {
          const self = m.user_id === me.data?.id;
          const removable = m.role !== "owner" && (owner || self);
          return (
            <li key={m.user_id} className="row memory-row">
              <div className="memory-main">
                <div>
                  {m.name || m.email} {self && <span className="muted">{t("members.you")}</span>}
                </div>
                <div className="muted small">
                  <Chip>{m.role === "owner" ? t("members.owner") : t("members.member")}</Chip> {m.name && m.email}
                </div>
              </div>
              {removable && (
                <button
                  type="button"
                  className="btn btn-small btn-ghost btn-danger-text"
                  disabled={act.busy}
                  onClick={() => void remove(m)}
                >
                  {self ? t("members.leave") : t("members.remove")}
                </button>
              )}
            </li>
          );
        })}
      </ul>
      {owner && <InvitesList projectId={project.id} />}
      {act.error && <ErrorNote message={act.error} />}
    </section>
  );
}

/** Long entries show two lines until opened, so the section stays scannable. */
const MEMORY_CLAMP_CHARS = 180;

function MemoryBody({ body }: { body: string }) {
  const { t } = useTranslation("projects");
  const [open, setOpen] = useState(false);
  const long = body.length > MEMORY_CLAMP_CHARS;
  return (
    <>
      <Prose text={body} className={long && !open ? "memory-clamped" : undefined} />
      {long && (
        <button type="button" className="link-btn small" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
          {open ? t("memory.showLess") : t("memory.showMore")}
        </button>
      )}
    </>
  );
}

function SettingsSection({ project, onSaved }: { project: Project; onSaved: (p: Project) => void }) {
  const { t } = useTranslation(["projects", "common"]);
  const act = useAction();
  const [description, setDescription] = useState(project.description);
  const [testCommand, setTestCommand] = useState(project.test_command);
  const [budget, setBudget] = useState(String(project.budget_usd));
  const [saved, setSaved] = useState(false);
  const budgetInput = useRef<HTMLInputElement>(null);

  // Reset the form when another project is opened (not on every live refresh).
  useEffect(() => {
    setDescription(project.description);
    setTestCommand(project.test_command);
    setBudget(String(project.budget_usd));
    setSaved(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [project.id]);

  const budgetNum = Number(budget);
  const budgetValid = budget.trim() !== "" && Number.isFinite(budgetNum) && budgetNum >= 0;
  const dirty =
    description !== project.description ||
    testCommand !== project.test_command ||
    (budgetValid && budgetNum !== project.budget_usd);
  const need = useMissing(budgetValid ? undefined : t("settings.budgetInvalid"));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(budgetInput.current) || !dirty) return;
    const body: ProjectUpdate = {};
    if (description !== project.description) body.description = description;
    if (testCommand !== project.test_command) body.test_command = testCommand;
    if (budgetNum !== project.budget_usd) body.budget_usd = budgetNum;
    setSaved(false);
    const next = await act.run(() => api.updateProject(project.id, body));
    if (next) {
      onSaved(next);
      setDescription(next.description);
      setTestCommand(next.test_command);
      setBudget(String(next.budget_usd));
      setSaved(true);
    }
  };

  return (
    <section className="section anchor" id="settings">
      <details className="card disclosure">
        <summary>
          <h2>{t("settings.title")}</h2>
        </summary>
        <form className="form" noValidate onSubmit={(e) => void submit(e)}>
          <Field label={t("settings.description")}>
            <textarea rows={3} value={description} onChange={(e) => setDescription(e.target.value)} />
          </Field>
          <div className="form-row">
            <Field label={t("settings.testCommand")} hint={t("settings.testCommandHint")}>
              <input
                className="mono"
                value={testCommand}
                onChange={(e) => setTestCommand(e.target.value)}
                autoCapitalize="off"
                autoCorrect="off"
                spellCheck={false}
              />
            </Field>
            <Field label={t("settings.budget")} hint={t("settings.budgetHint")}>
              <input
                type="number"
                inputMode="decimal"
                min="0"
                step="any"
                ref={budgetInput}
                value={budget}
                onChange={(e) => setBudget(e.target.value)}
                aria-invalid={!budgetValid}
              />
            </Field>
          </div>
          {act.error && <ErrorNote message={act.error} />}
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={(budgetValid && !dirty) || act.busy}>
              {act.busy ? t("common:actions.saving") : t("settings.save")}
            </button>
            <MissingNote note={need.note} id={need.id} />
            {saved && !dirty && <span className="muted">{t("settings.saved")}</span>}
          </div>
        </form>
      </details>
    </section>
  );
}
