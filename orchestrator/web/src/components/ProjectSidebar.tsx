import { useState, type CSSProperties, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link, useLocation, useMatch } from "react-router-dom";
import type { Artifact, Brief, Schedule, TaskRef, Ticket } from "../api/types";
import { artifactMark, sortArtifacts } from "../lib/artifacts";
import { GENERAL, unreadCount } from "../lib/chat";
import { agentHue, formatBudget, formatStart, formatStartShort, formatUSD } from "../lib/format";
import { nextStart, scheduleState } from "../lib/schedules";
import { groupTickets, statusLabel, taskPath, ticketStateKey } from "../lib/tickets";
import { useProjectScope } from "./ProjectScope";
import { useNow } from "../hooks/util";
import i18n from "../i18n";
import { RepeatMark, StatusMark } from "./ui";
import { Icon } from "./icons";

const FINISHED_SHOWN = 5;
const CLOSED_KEY = "melechet-ai.sidebar-sections-closed";

function readClosed(): Set<string> {
  try {
    const v: unknown = JSON.parse(window.localStorage.getItem(CLOSED_KEY) ?? "[]");
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []);
  } catch {
    return new Set();
  }
}

/** One collapsible group of the sidebar. Its heading is the toggle. */
function SidebarSection({
  id,
  label,
  count,
  accent = false,
  collapsed,
  onToggle,
  children,
}: {
  id: string;
  label: string;
  count?: number;
  accent?: boolean;
  collapsed: boolean;
  onToggle: (id: string) => void;
  children: ReactNode;
}) {
  return (
    <section className="sidebar-group">
      <h2 className="queue-heading" id={`sidebar-group-${id}`}>
        <button
          type="button"
          className="section-toggle"
          aria-expanded={!collapsed}
          aria-controls={`sidebar-section-${id}`}
          onClick={() => onToggle(id)}
        >
          <Icon name="chevron" size={12} className="section-chevron" />
          {label}
          {count !== undefined && (
            <span className={`queue-count num${accent ? " queue-count-needs" : ""}`}>{count}</span>
          )}
        </button>
      </h2>
      <div id={`sidebar-section-${id}`} hidden={collapsed}>
        {children}
      </div>
    </section>
  );
}

type Props = {
  /** Puts the drawer away on narrow screens, after opening a chat or an artifact. */
  onClose: () => void;
};

/**
 * Navigation for the project in scope: its tickets in their queues, its chats
 * and artifacts, and the project page's sections. It is the part of the
 * sidebar under the main menu (see Sidebar.tsx).
 */
export function ProjectSidebar({ onClose }: Props) {
  const { t } = useTranslation(["projects", "common"]);
  const scope = useProjectScope();
  // Finished and cancelled lists show their latest few until "Show all".
  const [showAll, setShowAll] = useState<ReadonlySet<string>>(new Set());
  // Agents you can chat with: those already in the conversation first.
  const agentSlugs = scope.agents.map((a) => a.slug);
  const spoke = new Set((scope.messages ?? []).map((m) => m.channel).filter((c) => c !== GENERAL));
  const chatAgents = scope.agents
    .filter((a) => a.stage !== "retired" || spoke.has(a.slug))
    .map((a) => a.slug)
    .sort((a, b) => Number(spoke.has(b)) - Number(spoke.has(a)));
  const briefs = scope.briefs ?? [];
  const briefsNeedingYou = briefs.filter((b) => b.needs_you).length;
  const [closed, setClosed] = useState(readClosed);
  const toggle = (id: string) =>
    setClosed((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      try {
        window.localStorage.setItem(CLOSED_KEY, JSON.stringify([...next]));
      } catch {
        /* storage unavailable: the choice lasts for this visit only */
      }
      return next;
    });
  const files = sortArtifacts((scope.artifacts ?? []).filter((a) => !a.supporting));
  const schedules = scope.schedules.filter((s) => s.state !== "ended");
  const { pathname } = useLocation();
  // The ticket whose task list is folded away; opening another ticket shows its list again.
  const [folded, setFolded] = useState("");

  const { projectId, ticketId, project, tickets } = scope;
  if (!projectId) return null;

  const base = `/projects/${projectId}`;
  // The open ticket lists its tasks under it; which one follows from the URL.
  const openTasks = ticketId ? scope.taskRefs.filter((k) => k.ticket_id === ticketId) : [];
  const tasksFolded = folded !== "" && folded === ticketId;
  const groups = groupTickets(tickets ?? []).filter((g) => g.tickets.length > 0);

  return (
    <nav className="sidebar-section" aria-label={t("sidebar.label")}>
      <div className="sidebar-head">
        <Link
          to={base}
          className="sidebar-project"
          aria-current={ticketId || pathname.startsWith("/schedules/") ? undefined : "page"}
          title={project?.name}
        >
          {project?.name ?? (scope.projectLoading ? t("common:actions.loading") : t("sidebar.project"))}
        </Link>
      </div>

      <div className="sidebar-body">
        {project && (
          <p className="sidebar-budget">
            {project.budget_usd > 0 ? (
              <>
                <Trans
                  t={t}
                  i18nKey="sidebar.spentOf"
                  values={{ spent: formatUSD(project.spent_usd), budget: formatBudget(project.budget_usd) }}
                  components={{ spent: <span className="num" />, budget: <span className="num" /> }}
                />
                {project.spent_usd >= project.budget_usd && (
                  <span className="budget-flag danger">{t("sidebar.budgetReached")}</span>
                )}
              </>
            ) : (
              <Trans
                t={t}
                i18nKey="sidebar.spentNoBudget"
                values={{ spent: formatUSD(project.spent_usd) }}
                components={{ spent: <span className="num" /> }}
              />
            )}
          </p>
        )}
        {!project && scope.projectError && <p className="sidebar-note text-danger">{t("sidebar.projectError")}</p>}

        <Link to={`${base}#new`} className="btn btn-primary sidebar-new">
          <span aria-hidden="true">+</span> {t("sidebar.newTicket")}
        </Link>

        {scope.ticketsLoading && <p className="sidebar-note muted">{t("sidebar.loadingTickets")}</p>}
        {scope.ticketsError && (
          <p className="sidebar-note text-danger">
            {t("sidebar.ticketsError")}{" "}
            <button type="button" className="link-btn" onClick={scope.reload}>
              {t("sidebar.tryAgain")}
            </button>
          </p>
        )}
        {tickets && tickets.length === 0 && <p className="sidebar-note muted">{t("sidebar.noTickets")}</p>}

        {groups.map((g) => {
          const capped = (g.id === "finished" || g.id === "cancelled") && g.tickets.length > FINISHED_SHOWN;
          const open = showAll.has(g.id);
          const limited = capped && !open;
          const shown = limited
            ? g.tickets.filter((tk, i) => i < FINISHED_SHOWN || tk.id === ticketId)
            : g.tickets;
          const headingId = `sidebar-group-${g.id}`;
          return (
            <SidebarSection
              key={g.id}
              id={g.id}
              label={g.label}
              count={g.tickets.length}
              accent={g.id === "needs"}
              collapsed={closed.has(g.id)}
              onToggle={toggle}
            >
              <ul aria-labelledby={headingId}>
                {shown.map((tk) => (
                  <li key={tk.id}>
                    <TicketLink
                      ticket={tk}
                      current={tk.id === ticketId}
                      expanded={tk.id === ticketId && openTasks.length > 0 ? !tasksFolded : undefined}
                      onToggle={() => setFolded(tasksFolded ? "" : tk.id)}
                    />
                    {tk.id === ticketId && openTasks.length > 0 && !tasksFolded && (
                      <TaskOutline ticketId={tk.id} tasks={openTasks} />
                    )}
                  </li>
                ))}
              </ul>
              {capped && (
                <button
                  type="button"
                  className="link-btn sidebar-more"
                  aria-expanded={open}
                  onClick={() =>
                    setShowAll((cur) => {
                      const next = new Set(cur);
                      if (next.has(g.id)) next.delete(g.id);
                      else next.add(g.id);
                      return next;
                    })
                  }
                >
                  {open ? t("sidebar.showFewer") : t("sidebar.showAll", { count: g.tickets.length })}
                </button>
              )}
            </SidebarSection>
          );
        })}

        {briefs.length > 0 && (
          <SidebarSection
            id="briefs"
            label={t("sidebar.briefs")}
            count={briefsNeedingYou || briefs.length}
            accent={briefsNeedingYou > 0}
            collapsed={closed.has("briefs")}
            onToggle={toggle}
          >
            <ul aria-labelledby="sidebar-group-briefs">
              {briefs.map((b) => (
                <li key={b.id}>
                  <Link to={`${base}#brief-${b.id}`} className="sidebar-link sidebar-schedule" title={b.title}>
                    <StatusMark status={briefMark(b)} />
                    <span className="sidebar-ticket-title">{b.title || t("sidebar.brief")}</span>
                    <span className="sidebar-when num" aria-hidden="true">
                      {briefShort(b)}
                    </span>
                    <span className="sr-only">, {briefShort(b)}</span>
                  </Link>
                </li>
              ))}
            </ul>
          </SidebarSection>
        )}

        {schedules.length > 0 && (
          <SidebarSection
            id="schedules"
            label={t("sidebar.schedules")}
            count={schedules.length}
            collapsed={closed.has("schedules")}
            onToggle={toggle}
          >
            <ul aria-labelledby="sidebar-group-schedules">
              {schedules.map((s) => (
                <li key={s.id}>
                  <ScheduleLink schedule={s} current={pathname === `/schedules/${s.id}`} />
                </li>
              ))}
            </ul>
          </SidebarSection>
        )}

        <SidebarSection id="chats" label={t("sidebar.chats")} collapsed={closed.has("chats")} onToggle={toggle}>
          <ul aria-labelledby="sidebar-group-chats">
            {[GENERAL, ...chatAgents].map((channel) => {
              const unread =
                scope.openChat === channel ? 0 : unreadCount(scope.messages ?? [], channel, scope.chatSeen[channel] ?? "");
              return (
                <li key={channel || "general"}>
                  <button
                    type="button"
                    className="sidebar-link sidebar-chat"
                    aria-pressed={scope.openChat === channel}
                    onClick={() => {
                      scope.showChat(channel);
                      onClose();
                    }}
                  >
                    {channel === GENERAL ? (
                      <span className="sidebar-ticket-title">{t("sidebar.general")}</span>
                    ) : (
                      <span
                        className="sidebar-ticket-title agent-name"
                        style={{ "--agent-hue": agentHue(channel, agentSlugs) } as CSSProperties}
                      >
                        @{channel}
                      </span>
                    )}
                    {unread > 0 && (
                      <span className="queue-count queue-count-needs num" aria-label={t("sidebar.unread", { count: unread })}>
                        {unread > 99 ? "99+" : unread}
                      </span>
                    )}
                  </button>
                </li>
              );
            })}
          </ul>
        </SidebarSection>

        {files.length > 0 && (
          <SidebarSection
            id="artifacts"
            label={t("sidebar.artifacts")}
            count={files.length}
            collapsed={closed.has("artifacts")}
            onToggle={toggle}
          >
            <ArtifactTree
              projectId={projectId}
              files={files}
              openId={scope.openArtifact?.id}
              onOpen={(a) => {
                scope.showArtifact(a);
                onClose();
              }}
            />
          </SidebarSection>
        )}

        <SidebarSection id="project" label={t("sidebar.project")} collapsed={closed.has("project")} onToggle={toggle}>
          <ul aria-labelledby="sidebar-group-project">
            <li>
              <Link to={`${base}#overview`} className="sidebar-link">
                {t("sidebar.overview")}
              </Link>
            </li>
            <li>
              <Link to={`${base}#briefs`} className="sidebar-link">
                {t("sidebar.briefs")}
              </Link>
            </li>
            <li>
              <Link to={`${base}#code`} className="sidebar-link">
                {t("sidebar.code")}
              </Link>
            </li>
            <li>
              <Link to={`${base}#memory`} className="sidebar-link">
                {t("sidebar.memory")}
              </Link>
            </li>
            <li>
              <Link to={`${base}#members`} className="sidebar-link">
                {t("sidebar.members")}
              </Link>
            </li>
            <li>
              <Link to={`${base}#settings`} className="sidebar-link">
                {t("sidebar.settings")}
              </Link>
            </li>
          </ul>
        </SidebarSection>
      </div>
    </nav>
  );
}

/**
 * A ticket in the sidebar. The open ticket lists its tasks below; clicking it
 * again while on its overview folds and unfolds that list. `expanded` is
 * undefined for a ticket with no task list to fold.
 */
function TicketLink({
  ticket: tk,
  current,
  expanded,
  onToggle,
}: {
  ticket: Ticket;
  current: boolean;
  expanded?: boolean;
  onToggle?: () => void;
}) {
  const { t } = useTranslation("projects");
  const { pathname } = useLocation();
  const state = ticketStateKey(tk);
  const label = statusLabel(state);
  const title = (tk.title || tk.request).trim() || t("sidebar.untitledTicket");
  // A scheduled run is titled "<schedule> · <date>"; every run of a schedule
  // starts the same, so the date goes first where the width runs out.
  const prefix = tk.schedule_name ? `${tk.schedule_name} · ` : "";
  const runDate = prefix && title.startsWith(prefix) ? title.slice(prefix.length) : "";
  return (
    <Link
      to={`/tickets/${tk.id}`}
      className="sidebar-link sidebar-ticket"
      aria-current={current ? "page" : undefined}
      aria-expanded={expanded}
      title={t("sidebar.ticketTitle", { number: tk.number, title: title.slice(0, 200), state: label })}
      onClick={(e) => {
        // Already on this ticket's overview: the click folds the task list.
        if (expanded === undefined || pathname !== `/tickets/${tk.id}` || e.metaKey || e.ctrlKey || e.shiftKey) return;
        e.preventDefault();
        onToggle?.();
      }}
    >
      <StatusMark status={state} />
      <span className="ticket-num num">
        {tk.schedule_id && <RepeatMark />}#{tk.number}
      </span>
      <span className="sidebar-ticket-title">
        {runDate ? (
          <>
            {runDate} <span className="muted">· {tk.schedule_name}</span>
          </>
        ) : (
          title
        )}
      </span>
      <span className="sr-only">, {label}</span>
      {expanded !== undefined && (
        <span className={`sidebar-fold${expanded ? " sidebar-fold-open" : ""}`} aria-hidden="true">
          <Icon name="chevron" size={12} />
        </span>
      )}
    </Link>
  );
}

/** The open ticket's tasks, as shortcuts to each task's page. */
function TaskOutline({ ticketId, tasks }: { ticketId: string; tasks: TaskRef[] }) {
  const { t } = useTranslation("projects");
  const match = useMatch("/tickets/:id/tasks/:key");
  const currentKey = match?.params.id === ticketId ? match.params.key : undefined;
  return (
    <ul className="sidebar-tasks" aria-label={t("sidebar.tasksLabel")}>
      {tasks.map((k) => {
        const label = statusLabel(k.status);
        return (
          <li key={k.key}>
            <Link
              to={taskPath(ticketId, k.key)}
              className="sidebar-link sidebar-task"
              aria-current={k.key === currentKey ? "page" : undefined}
              title={t("sidebar.taskTitle", { key: k.key, title: k.title, state: label })}
            >
              <StatusMark status={k.status} />
              <span className="sidebar-task-key">{k.key}</span>
              <span className="sidebar-ticket-title">{k.title}</span>
              <span className="sr-only">, {label}</span>
            </Link>
          </li>
        );
      })}
    </ul>
  );
}

function briefMark(b: Brief): string {
  if (b.status === "review") return "plan_review";
  if (b.status === "failed") return "failed";
  if (b.status === "drafting") return "planning";
  return b.progress.done === b.progress.total ? "done" : "in_progress";
}

function briefShort(b: Brief): string {
  if (b.status === "review") return i18n.t("projects:sidebar.briefReview");
  if (b.status === "failed") return i18n.t("projects:sidebar.briefFailed");
  if (b.status === "drafting") return i18n.t("projects:sidebar.briefDrafting");
  return i18n.t("projects:sidebar.briefProgress", { done: b.progress.done, total: b.progress.total });
}

function ScheduleLink({ schedule: s, current }: { schedule: Schedule; current: boolean }) {
  const { t } = useTranslation("projects");
  const now = useNow(60_000);
  const next = nextStart(s);
  const state = scheduleState(s.state);
  const when = next ? formatStartShort(next, s.timezone, now) : s.state === "paused" ? t("sidebar.schedulePaused") : "";
  const said = next ? t("sidebar.scheduleNext", { when: formatStart(next, s.timezone) }) : state.label;
  return (
    <Link
      to={`/schedules/${s.id}`}
      className="sidebar-link sidebar-schedule"
      aria-current={current ? "page" : undefined}
      title={t("sidebar.scheduleTitle", { name: s.name, sentence: s.sentence, said })}
    >
      <span className={`status-mark ${s.state === "paused" ? "status-mark-warning" : "status-mark-on"}`} aria-hidden="true" />
      <span className="sidebar-ticket-title">{s.name}</span>
      {when && (
        <span className={`sidebar-when num${next ? "" : " sidebar-when-paused"}`} aria-hidden="true">
          {when}
        </span>
      )}
      <span className="sr-only">, {said}</span>
    </Link>
  );
}

type Folder = { name: string; path: string; folders: Folder[]; files: Artifact[]; count: number };

/** Arranges artifacts by the folders in their paths. Files keep their given order. */
function buildTree(files: Artifact[]): Folder {
  const root: Folder = { name: "", path: "", folders: [], files: [], count: 0 };
  for (const a of files) {
    const parts = a.name.split("/").filter(Boolean);
    let at = root;
    at.count++;
    for (const part of parts.slice(0, -1)) {
      const path = at.path ? `${at.path}/${part}` : part;
      let next = at.folders.find((f) => f.path === path);
      if (!next) {
        next = { name: part, path, folders: [], files: [], count: 0 };
        at.folders.push(next);
      }
      next.count++;
      at = next;
    }
    at.files.push(a);
  }
  const sort = (f: Folder) => {
    f.folders.sort((x, y) => x.name.localeCompare(y.name));
    f.folders.forEach(sort);
  };
  sort(root);
  return root;
}

const FOLDERS_KEY = "melechet-ai.artifact-folders";

function readFolders(): Record<string, boolean> {
  try {
    const v: unknown = JSON.parse(window.localStorage.getItem(FOLDERS_KEY) ?? "{}");
    return v && typeof v === "object" ? (v as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

/**
 * The project's artifacts as a folder tree. Files at the top level come
 * first, then folders. Top-level folders start open and deeper ones closed;
 * what the user opens or closes is remembered per project.
 */
function ArtifactTree({
  projectId,
  files,
  openId,
  onOpen,
}: {
  projectId: string;
  files: Artifact[];
  openId: string | undefined;
  onOpen: (a: Artifact) => void;
}) {
  const { t } = useTranslation("projects");
  const [choices, setChoices] = useState(readFolders);
  const root = buildTree(files);
  const openPath = files.find((a) => a.id === openId)?.name ?? "";

  const isOpen = (f: Folder, depth: number) => {
    const chosen = choices[`${projectId}:${f.path}`];
    // The folder holding the artifact on screen is always shown.
    if (chosen === undefined && openPath.startsWith(`${f.path}/`)) return true;
    return chosen ?? depth === 0;
  };
  const toggle = (f: Folder, depth: number) => {
    const next = { ...choices, [`${projectId}:${f.path}`]: !isOpen(f, depth) };
    setChoices(next);
    try {
      window.localStorage.setItem(FOLDERS_KEY, JSON.stringify(next));
    } catch {
      /* storage unavailable: the choice lasts for this visit only */
    }
  };

  const renderFolder = (f: Folder, depth: number) => (
    <ul className={depth === 0 ? undefined : "tree-children"} aria-label={f.path || t("sidebar.artifacts")} role={depth === 0 ? "tree" : "group"}>
      {f.files.map((a) => (
        <li key={a.id} role="treeitem" aria-selected={openId === a.id}>
          <button
            type="button"
            className="sidebar-link sidebar-artifact"
            aria-pressed={openId === a.id}
            title={t("sidebar.openArtifact", { name: a.name })}
            onClick={() => onOpen(a)}
          >
            <span className="artifact-kind" aria-hidden="true">
              <Icon name={artifactMark(a)} size={14} />
            </span>
            <span className="sidebar-ticket-title">{a.name.split("/").pop()}</span>
          </button>
        </li>
      ))}
      {f.folders.map((sub) => {
        const open = isOpen(sub, depth);
        return (
          <li key={sub.path} role="treeitem" aria-expanded={open}>
            <button
              type="button"
              className="sidebar-link sidebar-folder"
              aria-expanded={open}
              title={sub.path}
              onClick={() => toggle(sub, depth)}
            >
              <Icon name="chevron" size={12} className="section-chevron" />
              <span className="sidebar-ticket-title">{sub.name}</span>
              <span className="queue-count num">{sub.count}</span>
            </button>
            {open && renderFolder(sub, depth + 1)}
          </li>
        );
      })}
    </ul>
  );

  return renderFolder(root, 0);
}
