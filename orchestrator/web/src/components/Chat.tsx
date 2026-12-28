import {
  Fragment,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../api/client";
import type { Agent, Message, TaskRef, Ticket } from "../api/types";
import { useAction, useMissing } from "../hooks/util";
import { GENERAL } from "../lib/chat";
import { markdown } from "../lib/markdown";
import { agentHue } from "../lib/format";
import { useProjectScope } from "./ProjectScope";
import { SidePanel } from "./SidePanel";
import { Empty, ErrorNote, Loading, MissingNote, RelTime } from "./ui";
import { statusLabel, taskPath } from "../lib/tickets";
import { Icon } from "./icons";

/** One chat of the project in the side panel: the general chat or one agent's. */
export function ChatPanel({ channel, onClose }: { channel: string; onClose: () => void }) {
  const { t } = useTranslation("tickets");
  const scope = useProjectScope();
  const agent = scope.agents.find((a) => a.slug === channel);
  const hue = channel === GENERAL ? undefined : agentHue(channel, scope.agents.map((a) => a.slug));
  const messages = scope.messages?.filter((m) => m.channel === channel);
  const projectId = scope.projectId ?? "";
  const markChatSeen = scope.markChatSeen;

  // Having the chat open counts as reading it.
  const last = messages?.[messages.length - 1]?.created_at;
  useEffect(() => {
    if (projectId && last) markChatSeen(channel, last);
  }, [projectId, channel, last, markChatSeen]);

  return (
    <SidePanel
      label={channel === GENERAL ? t("chat.general") : t("chat.withAgent", { channel })}
      focusKey={`chat:${channel}`}
      onClose={onClose}
      title={
        channel === GENERAL ? (
          <>
            <strong>{t("chat.general")}</strong>
            <span className="muted small">{scope.project?.name}</span>
          </>
        ) : (
          <>
            <strong className="agent-name" style={{ "--agent-hue": hue } as CSSProperties}>
              @{channel}
            </strong>
            <span className="muted small">{agent ? agent.name : t("chat.agentFallback")}</span>
          </>
        )
      }
    >
      <div className="chat">
        <MessageList
          messages={messages}
          error={scope.messagesError}
          onRetry={scope.reloadMessages}
          agents={scope.agents}
          tickets={scope.tickets ?? []}
          empty={
            channel === GENERAL
              ? t("chat.emptyGeneral")
              : t("chat.emptyAgent", { channel })
          }
        />
        <Composer
          key={`${projectId}:${channel}:${scope.chatDraft}`}
          projectId={projectId}
          channel={channel}
          draft={scope.chatDraft}
          agents={scope.agents}
          tickets={scope.tickets ?? []}
          tasks={scope.taskRefs}
          onPosted={scope.addMessage}
        />
      </div>
    </SidePanel>
  );
}

function MessageList({
  messages,
  error,
  onRetry,
  agents,
  tickets,
  empty,
}: {
  messages: Message[] | undefined;
  error: string | undefined;
  onRetry: () => void;
  agents: Agent[];
  tickets: Ticket[];
  empty: string;
}) {
  const { t } = useTranslation("tickets");
  const listRef = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const count = messages?.length ?? 0;

  // Follow new messages unless the user has scrolled up to read history.
  useLayoutEffect(() => {
    const el = listRef.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [count]);

  useEffect(() => {
    const el = listRef.current;
    if (!el || !("ResizeObserver" in window)) return;
    const ro = new ResizeObserver(() => {
      if (stick.current) el.scrollTop = el.scrollHeight;
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  return (
    <div
      className="chat-list"
      ref={listRef}
      onScroll={(e) => {
        const el = e.currentTarget;
        stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
      }}
    >
      {!messages && !error && <Loading />}
      {error && <ErrorNote message={error} onRetry={onRetry} />}
      {messages && messages.length === 0 && <Empty title={t("chat.noMessages")}>{empty}</Empty>}
      {messages?.map((m) => <MessageItem key={m.id} m={m} agents={agents} tickets={tickets} />)}
    </div>
  );
}

/** Turns "#4" and "#4/T2" in a message into links to the ticket. */
function withRefs(body: string, tickets: Ticket[]): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /#(\d{1,9})(\/[A-Za-z0-9][A-Za-z0-9_-]{0,15})?/g;
  let last = 0;
  for (let m = re.exec(body); m; m = re.exec(body)) {
    const ticket = tickets.find((t) => String(t.number) === m[1]);
    if (!ticket) continue;
    out.push(body.slice(last, m.index));
    out.push(
      <Link
        key={m.index}
        to={m[2] ? taskPath(ticket.id, m[2].slice(1)) : `/tickets/${ticket.id}`}
        className="ref"
        title={ticket.title || ticket.request}
      >
        {m[0]}
      </Link>,
    );
    last = m.index + m[0].length;
  }
  out.push(body.slice(last));
  return out;
}

function MessageItem({ m, agents, tickets }: { m: Message; agents: Agent[]; tickets: Ticket[] }) {
  const { t } = useTranslation("tickets");
  const author = m.author_kind === "user" ? t("chat.you") : m.author || m.author_kind;
  // Each agent keeps one colour for its name, so speakers are easy to tell apart.
  const hue = m.author_kind === "agent" ? agentHue(m.author, agents.map((a) => a.slug)) : undefined;
  const ticket = m.ticket_id ? tickets.find((t) => t.id === m.ticket_id) : undefined;
  // Say which ticket a message belongs to unless its text already does.
  const showTicket = ticket && !new RegExp(`#${ticket.number}(?!\\d)`).test(m.body);
  return (
    <article className={`msg msg-${m.author_kind}`}>
      <header className="msg-head">
        <span
          className={hue === undefined ? "msg-author" : "msg-author agent-name"}
          style={hue === undefined ? undefined : ({ "--agent-hue": hue } as CSSProperties)}
        >
          {m.author_kind === "agent" ? "@" : ""}
          {author}
        </span>
        {m.recipient && m.recipient !== "user" && m.channel === GENERAL && (
          <span className="msg-recipient">
            <Icon name="arrowRight" size={12} /> {m.recipient}
          </span>
        )}
        {showTicket && (
          <Link to={`/tickets/${ticket.id}`} className="ref small" title={ticket.title || ticket.request}>
            #{ticket.number}
          </Link>
        )}
        {m.reconstruction && (
          <span className="tag tag-warning" title={t("chat.reconstructionTitle")}>
            {t("chat.reconstruction")}
          </span>
        )}
        <span className="msg-time muted">
          <RelTime ts={m.created_at} />
        </span>
      </header>
      {/* Markdown built as React elements: HTML in the body is never interpreted. */}
      <div className="msg-body prose">
        {markdown(m.body, (text) =>
          withRefs(text, tickets).map((part, i) => <Fragment key={i}>{part}</Fragment>),
        )}
      </div>
    </article>
  );
}

/** What is being picked: an agent after "@", or a ticket or task after "!". */
type Trigger = { kind: "agent" | "ref"; start: number; query: string };
type Option = { key: string; insert: string; label: string; detail: string };

/** The "@partial" or "!partial" being typed immediately before the caret, if any. */
function triggerAt(text: string, caret: number, allowAgents: boolean): Trigger | null {
  const before = text.slice(0, caret);
  const m = /(^|\s)([@!])([A-Za-z0-9_.\/#-]*)$/.exec(before);
  if (!m) return null;
  const kind = m[2] === "@" ? "agent" : "ref";
  if (kind === "agent" && !allowAgents) return null;
  const query = m[3] ?? "";
  return { kind, start: caret - query.length - 1, query };
}

function optionsFor(trigger: Trigger, agents: Agent[], tickets: Ticket[], tasks: TaskRef[]): Option[] {
  const q = trigger.query.toLowerCase().replace(/^#/, "");
  if (trigger.kind === "agent") {
    return agents
      .filter((a) => a.stage !== "retired")
      .filter((a) => a.slug.toLowerCase().includes(q) || a.name.toLowerCase().includes(q))
      .sort(
        (a, b) =>
          Number(!a.slug.toLowerCase().startsWith(q)) - Number(!b.slug.toLowerCase().startsWith(q)) ||
          a.slug.localeCompare(b.slug),
      )
      .slice(0, 8)
      .map((a) => ({ key: `@${a.slug}`, insert: `@${a.slug}`, label: `@${a.slug}`, detail: `${a.name} · ${a.role}` }));
  }
  // Tickets first, newest first; then their tasks. "4/" narrows to ticket 4's tasks.
  const ticketOptions = [...tickets]
    .sort((a, b) => b.number - a.number)
    .map((t) => ({
      key: `#${t.number}`,
      insert: `#${t.number}`,
      label: `#${t.number}`,
      detail: `${t.title || t.request} · ${statusLabel(t.status)}`,
      match: `${t.number} ${(t.title || t.request).toLowerCase()}`,
      exact: String(t.number) === q,
    }));
  const taskOptions = [...tasks]
    .sort((a, b) => b.ticket_number - a.ticket_number)
    .map((k) => ({
      key: k.ref,
      insert: k.ref,
      label: k.ref,
      detail: `${k.title} · ${k.status}`,
      match: `${k.ref.slice(1).toLowerCase()} ${k.key.toLowerCase()} ${k.title.toLowerCase()}`,
      exact: false,
    }));
  const pool = q.includes("/") ? taskOptions : [...ticketOptions, ...taskOptions];
  return pool
    .filter((o) => o.match.includes(q))
    .sort((a, b) => Number(b.exact) - Number(a.exact))
    .slice(0, 10);
}

function Composer({
  projectId,
  channel,
  draft,
  agents,
  tickets,
  tasks,
  onPosted,
}: {
  projectId: string;
  channel: string;
  draft: string;
  agents: Agent[];
  tickets: Ticket[];
  tasks: TaskRef[];
  onPosted: (m: Message) => void;
}) {
  const { t } = useTranslation(["tickets", "common"]);
  const act = useAction();
  const [text, setText] = useState(draft);
  const [trigger, setTrigger] = useState<Trigger | null>(null);
  const [active, setActive] = useState(0);
  const input = useRef<HTMLTextAreaElement>(null);
  const need = useMissing(text.trim() === "" ? t("chat.missing") : undefined);
  const pendingCaret = useRef<number | null>(null);
  // In a direct chat everything already goes to that agent.
  const allowAgents = channel === GENERAL;

  const options = trigger ? optionsFor(trigger, agents, tickets, tasks) : [];
  const showOptions = options.length > 0;
  const activeIndex = Math.min(active, Math.max(0, options.length - 1));

  useEffect(() => {
    const el = input.current;
    if (!el) return;
    el.focus();
    el.setSelectionRange(el.value.length, el.value.length);
  }, []);

  useEffect(() => {
    if (pendingCaret.current !== null && input.current) {
      input.current.setSelectionRange(pendingCaret.current, pendingCaret.current);
      pendingCaret.current = null;
    }
  }, [text]);

  const pick = (o: Option) => {
    const el = input.current;
    if (!trigger || !el) return;
    const caret = el.selectionStart;
    const next = `${text.slice(0, trigger.start)}${o.insert} ${text.slice(caret)}`;
    pendingCaret.current = trigger.start + o.insert.length + 1;
    setText(next);
    setTrigger(null);
    el.focus();
  };

  const send = async () => {
    if (act.busy || !need.check(input.current)) return;
    const body = text.trim();
    const msg = await act.run(() => api.postProjectMessage(projectId, body, channel || undefined));
    if (msg) {
      setText("");
      setTrigger(null);
      onPosted(msg);
    }
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (showOptions) {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setActive((activeIndex + 1) % options.length);
        return;
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        setActive((activeIndex - 1 + options.length) % options.length);
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        const choice = options[activeIndex];
        if (choice) {
          e.preventDefault();
          pick(choice);
          return;
        }
      }
      if (e.key === "Escape") {
        e.preventDefault(); // closes the list, not the panel
        setTrigger(null);
        return;
      }
    }
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      void send();
    }
  };

  return (
    <form
      className="composer"
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      {act.error && <ErrorNote message={act.error} />}
      <div className="composer-row">
        <div className="composer-input">
          {showOptions && (
            <ul className="mention-list" role="listbox" aria-label={trigger?.kind === "agent" ? t("chat.agentsList") : t("chat.refsList")}>
              {options.map((o, i) => (
                <li key={o.key} role="option" aria-selected={i === activeIndex}>
                  <button
                    type="button"
                    className={`mention${i === activeIndex ? " mention-active" : ""}`}
                    // Keep focus in the textarea so the caret position survives.
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => pick(o)}
                  >
                    <span>{o.label}</span>
                    <span className="muted small mention-detail">{o.detail}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
          <textarea
            ref={input}
            rows={2}
            value={text}
            aria-label={t("chat.message")}
            placeholder={allowAgents ? t("chat.placeholderGeneral") : t("chat.placeholderAgent", { channel })}
            onChange={(e) => {
              setText(e.target.value);
              setTrigger(triggerAt(e.target.value, e.target.selectionStart, allowAgents));
              setActive(0);
            }}
            onSelect={(e) => {
              const el = e.currentTarget;
              const next = triggerAt(el.value, el.selectionStart, allowAgents);
              setTrigger((prev) =>
                prev?.kind === next?.kind && prev?.start === next?.start && prev?.query === next?.query ? prev : next,
              );
            }}
            onBlur={() => setTrigger(null)}
            onKeyDown={onKeyDown}
          />
        </div>
        <button type="submit" className="btn btn-primary" disabled={act.busy}>
          {act.busy ? t("chat.sending") : t("common:actions.send")}
        </button>
      </div>
      <MissingNote field note={need.note} id={need.id} />
      <p className="composer-hint muted small">{t("chat.hint")}</p>
    </form>
  );
}
