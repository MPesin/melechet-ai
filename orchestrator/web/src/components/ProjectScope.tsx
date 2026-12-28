import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { api } from "../api/client";
import type { Agent, Artifact, Brief, Message, Project, Schedule, TaskRef, Ticket } from "../api/types";
import { mergeMessages } from "../lib/chat";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useDebounced } from "../hooks/util";

/**
 * The project the current page belongs to, with its tickets, loaded once and
 * kept live for both the sidebar and the page. Pages declare where they are
 * with `useDeclareProject`; everything else reads `useProjectScope`.
 */
export type ProjectScope = {
  /** Undefined on pages outside any project (projects list, fleet). */
  projectId: string | undefined;
  /** The ticket being viewed, if any. */
  ticketId: string | undefined;
  project: Project | undefined;
  projectLoading: boolean;
  projectError: string | undefined;
  tickets: Ticket[] | undefined;
  ticketsLoading: boolean;
  ticketsError: string | undefined;
  /** The project's schedules; empty until they have loaded. */
  schedules: Schedule[];
  /** The project's briefs, newest first; undefined until they have loaded. */
  briefs: Brief[] | undefined;
  /** Put a brief returned by a mutation in place (or add it). */
  setBrief: (b: Brief) => void;
  removeBrief: (id: string) => void;
  /** Files the agents produced across the project, newest copy of each path. */
  artifacts: Artifact[] | undefined;
  /** The artifact shown in the side panel, if any. */
  openArtifact: Artifact | undefined;
  showArtifact: (a: Artifact) => void;
  /** The project's chat, every channel, oldest first. */
  messages: Message[] | undefined;
  messagesError: string | undefined;
  reloadMessages: () => void;
  addMessage: (m: Message) => void;
  /** When this user last read each chat, by channel; kept by the server for all their devices. */
  chatSeen: Record<string, string>;
  /** Record that a chat has been read up to a message's time. */
  markChatSeen: (channel: string, at: string) => void;
  /** The chat shown in the side panel: "" for general, an agent's slug, or undefined. */
  openChat: string | undefined;
  /** Text to start the composer with, e.g. a ticket reference. */
  chatDraft: string;
  showChat: (channel: string, draft?: string) => void;
  /** Close whatever the side panel shows. */
  closePanel: () => void;
  /** The agent registry, oldest first. */
  agents: Agent[];
  /** Every task of the project, by its "#3/T2" reference. */
  taskRefs: TaskRef[];
  /** Refetch soon; calls made close together are merged. */
  refresh: () => void;
  /** Refetch now, e.g. from a "Try again" button. */
  reload: () => void;
  /** Use the body returned by a project update. */
  setProject: (p: Project) => void;
  /** Show a ticket that was just created without waiting for the stream. */
  addTicket: (t: Ticket) => void;
};

type Declared = { projectId?: string; ticketId?: string };

const EMPTY: Declared = {};
const EMPTY_AGENTS: Agent[] = [];
const EMPTY_TASKS: TaskRef[] = [];
const EMPTY_SCHEDULES: Schedule[] = [];
const EMPTY_SEEN: Record<string, string> = {};
const ScopeContext = createContext<ProjectScope | null>(null);
const DeclareContext = createContext<((d: Declared) => void) | null>(null);

export function ProjectScopeProvider({ children }: { children: ReactNode }) {
  const [declared, setDeclared] = useState<Declared>(EMPTY);

  // A ticket page knows its project only once the ticket has loaded. If the
  // ticket is one we already listed, stay on that project so the sidebar does
  // not blink when moving between a project and its tickets.
  const known = useRef<{ projectId: string; ticketIds: Set<string> } | undefined>(undefined);
  const { ticketId } = declared;
  const projectId =
    declared.projectId ??
    (ticketId && known.current?.ticketIds.has(ticketId) ? known.current.projectId : undefined);

  const projectQ = useQuery(
    () => (projectId ? api.getProject(projectId) : Promise.resolve(undefined)),
    [projectId],
  );
  const ticketsQ = useQuery(
    async () => (projectId ? { projectId, list: await api.listTickets(projectId) } : undefined),
    [projectId],
  );

  const artifactsQ = useQuery(
    async () => (projectId ? { projectId, list: await api.listProjectArtifacts(projectId) } : undefined),
    [projectId],
  );
  const artifacts = artifactsQ.data && artifactsQ.data.projectId === projectId ? artifactsQ.data.list : undefined;

  const schedulesQ = useQuery(
    async () => (projectId ? { projectId, list: await api.listProjectSchedules(projectId) } : undefined),
    [projectId],
  );
  const schedules =
    schedulesQ.data && schedulesQ.data.projectId === projectId ? schedulesQ.data.list : EMPTY_SCHEDULES;

  const briefsQ = useQuery(
    async () => (projectId ? { projectId, list: await api.listBriefs(projectId) } : undefined),
    [projectId],
  );
  const briefs = briefsQ.data && briefsQ.data.projectId === projectId ? briefsQ.data.list : undefined;
  const setBriefsData = briefsQ.setData;
  const setBrief = useCallback(
    (b: Brief) =>
      setBriefsData((prev) => {
        if (!prev || prev.projectId !== b.project_id) return prev;
        const has = prev.list.some((x) => x.id === b.id);
        return {
          projectId: prev.projectId,
          list: has ? prev.list.map((x) => (x.id === b.id ? b : x)) : [b, ...prev.list],
        };
      }),
    [setBriefsData],
  );
  const removeBrief = useCallback(
    (id: string) =>
      setBriefsData((prev) => (prev ? { projectId: prev.projectId, list: prev.list.filter((x) => x.id !== id) } : prev)),
    [setBriefsData],
  );

  // One side panel: an artifact or a chat. Leaving the project closes it.
  type Panel = { projectId: string | undefined } & (
    | { kind: "artifact"; artifact: Artifact }
    | { kind: "chat"; channel: string; draft: string }
  );
  const [panel, setPanel] = useState<Panel>();
  const shown = panel && panel.projectId === projectId ? panel : undefined;
  const openArtifact = shown?.kind === "artifact" ? shown.artifact : undefined;
  const openChat = shown?.kind === "chat" ? shown.channel : undefined;
  const chatDraft = shown?.kind === "chat" ? shown.draft : "";
  const showArtifact = useCallback((a: Artifact) => setPanel({ projectId, kind: "artifact", artifact: a }), [projectId]);
  const showChat = useCallback(
    (channel: string, draft = "") => setPanel({ projectId, kind: "chat", channel, draft }),
    [projectId],
  );
  const closePanel = useCallback(() => setPanel(undefined), []);

  const agentsQ = useQuery(() => api.listAgents(), []);
  const tasksQ = useQuery(
    async () => (projectId ? { projectId, list: await api.listProjectTasks(projectId) } : undefined),
    [projectId],
  );
  const taskRefs = tasksQ.data && tasksQ.data.projectId === projectId ? tasksQ.data.list : EMPTY_TASKS;

  // The chat is merged by id so a slow fetch never drops a streamed message.
  const [chat, setChat] = useState<{ projectId: string; list: Message[] }>();
  const [messagesError, setMessagesError] = useState<string>();
  const projectRef = useRef(projectId);
  projectRef.current = projectId;
  const reloadMessages = useCallback(() => {
    const forProject = projectRef.current;
    if (!forProject) return;
    api.listProjectMessages(forProject).then(
      (list) => {
        if (projectRef.current !== forProject) return;
        setChat((prev) => ({
          projectId: forProject,
          list: mergeMessages(prev?.projectId === forProject ? prev.list : undefined, list),
        }));
        setMessagesError(undefined);
      },
      (e: unknown) => {
        if (projectRef.current === forProject) setMessagesError(e instanceof Error ? e.message : String(e));
      },
    );
  }, []);
  useEffect(() => {
    setMessagesError(undefined);
    reloadMessages();
  }, [projectId, reloadMessages]);
  const addMessage = useCallback((m: Message) => {
    setChat((prev) =>
      prev && prev.projectId === m.project_id ? { projectId: prev.projectId, list: mergeMessages(prev.list, [m]) } : prev,
    );
  }, []);
  const messages = chat && chat.projectId === projectId ? chat.list : undefined;

  const [seen, setSeen] = useState<{ projectId: string; marks: Record<string, string> }>();
  useEffect(() => {
    if (!projectId) return;
    let live = true;
    api.listChatReads(projectId).then(
      (rows) => live && setSeen({ projectId, marks: Object.fromEntries(rows.map((r) => [r.channel, r.seen_at])) }),
      () => live && setSeen({ projectId, marks: {} }),
    );
    return () => {
      live = false;
    };
  }, [projectId]);
  const chatSeen = seen && seen.projectId === projectId ? seen.marks : EMPTY_SEEN;
  const markChatSeen = useCallback(
    (channel: string, at: string) => {
      const forProject = projectRef.current;
      if (!forProject) return;
      setSeen((prev) => {
        const marks = prev && prev.projectId === forProject ? prev.marks : {};
        if ((marks[channel] ?? "") >= at) return prev;
        void api.markChatRead(forProject, channel, at).catch(() => undefined);
        return { projectId: forProject, marks: { ...marks, [channel]: at } };
      });
    },
    [],
  );

  const listed = ticketsQ.data;
  useEffect(() => {
    if (listed) known.current = { projectId: listed.projectId, ticketIds: new Set(listed.list.map((t) => t.id)) };
  }, [listed]);

  const reload = useCallback(() => {
    void projectQ.refetch(); // spend changes as work happens
    void ticketsQ.refetch();
    void artifactsQ.refetch();
    void tasksQ.refetch();
    void agentsQ.refetch();
    void schedulesQ.refetch();
    void briefsQ.refetch(); // a ticket ending can let the next one of a brief open
  }, [projectQ.refetch, ticketsQ.refetch, artifactsQ.refetch, tasksQ.refetch, agentsQ.refetch, schedulesQ.refetch, briefsQ.refetch]);
  const refresh = useDebounced(reload, 500);
  const refreshSchedules = useDebounced(() => void schedulesQ.refetch(), 500);
  const refreshBriefs = useDebounced(() => {
    void briefsQ.refetch();
    void projectQ.refetch(); // drafting a breakdown is spend
  }, 500);

  useStream(
    { projectId },
    {
      onEvent: (ev) => {
        // A schedule changing (paused, edited, a start recorded) touches only
        // the schedules; files a run merged announce themselves.
        if (ev.kind === "activity" && ev.activity === "schedule") refreshSchedules();
        else if (ev.kind === "activity" && ev.activity === "brief") refreshBriefs();
        else if (ev.kind === "activity") refresh();
        else if (ev.kind === "message") {
          if (ev.message) addMessage(ev.message);
          else reloadMessages();
        }
      },
      onReconnect: () => {
        refresh();
        reloadMessages();
      },
    },
    projectId !== undefined,
  );

  // useQuery clears its data in an effect, so for one render after the project
  // changes it still holds the previous project's data. Never hand that out.
  const project = projectQ.data && projectQ.data.id === projectId ? projectQ.data : undefined;
  const tickets = listed && listed.projectId === projectId ? listed.list : undefined;

  const setProjectData = projectQ.setData;
  const setTicketsData = ticketsQ.setData;
  const setProject = useCallback((p: Project) => setProjectData(p), [setProjectData]);
  const addTicket = useCallback(
    (t: Ticket) => {
      if (tickets && t.project_id === projectId) {
        setTicketsData((prev) =>
          prev && prev.projectId === t.project_id
            ? { projectId: prev.projectId, list: [t, ...prev.list.filter((x) => x.id !== t.id)] }
            : prev,
        );
      }
      refresh();
    },
    [tickets, projectId, setTicketsData, refresh],
  );

  const scope = useMemo<ProjectScope>(
    () => ({
      projectId,
      ticketId,
      project,
      projectLoading: projectId !== undefined && !project && !projectQ.error,
      projectError: projectQ.error,
      tickets,
      ticketsLoading: projectId !== undefined && !tickets && !ticketsQ.error,
      ticketsError: ticketsQ.error,
      schedules,
      briefs,
      setBrief,
      removeBrief,
      artifacts,
      openArtifact,
      showArtifact,
      messages,
      messagesError,
      reloadMessages,
      addMessage,
      chatSeen,
      markChatSeen,
      openChat,
      chatDraft,
      showChat,
      closePanel,
      agents: agentsQ.data ?? EMPTY_AGENTS,
      taskRefs,
      refresh,
      reload,
      setProject,
      addTicket,
    }),
    [
      projectId,
      ticketId,
      project,
      projectQ.error,
      tickets,
      ticketsQ.error,
      schedules,
      briefs,
      setBrief,
      removeBrief,
      artifacts,
      openArtifact,
      showArtifact,
      messages,
      messagesError,
      reloadMessages,
      addMessage,
      chatSeen,
      markChatSeen,
      openChat,
      chatDraft,
      showChat,
      closePanel,
      agentsQ.data,
      taskRefs,
      refresh,
      reload,
      setProject,
      addTicket,
    ],
  );

  return (
    <DeclareContext.Provider value={setDeclared}>
      <ScopeContext.Provider value={scope}>{children}</ScopeContext.Provider>
    </DeclareContext.Provider>
  );
}

export function useProjectScope(): ProjectScope {
  const scope = useContext(ScopeContext);
  if (!scope) throw new Error("useProjectScope must be used inside ProjectScopeProvider");
  return scope;
}

/**
 * Called by a page to say which project (and ticket) it is showing. Pass
 * `projectId` as undefined while it is not known yet. The declaration is
 * withdrawn when the page unmounts, which hides the sidebar.
 */
export function useDeclareProject(projectId: string | undefined, ticketId?: string) {
  const declare = useContext(DeclareContext);
  if (!declare) throw new Error("useDeclareProject must be used inside ProjectScopeProvider");
  useEffect(() => {
    declare({ projectId: projectId || undefined, ticketId: ticketId || undefined });
    return () => declare(EMPTY);
  }, [declare, projectId, ticketId]);
}
