import { API_BASE } from "./client";
import type { StreamEvent } from "./types";

export type StreamFilter = { ticketId?: string; projectId?: string };

export type StreamListener = {
  onEvent: (ev: StreamEvent) => void;
  /** The connection dropped and came back: events may have been missed. */
  onReconnect?: () => void;
};

const KINDS = ["activity", "run_event", "message", "notification"] as const;

type Conn = {
  url: string;
  es: EventSource | null;
  listeners: Set<StreamListener>;
  opened: boolean;
  failures: number;
  timer: number | undefined;
};

// One EventSource per distinct URL, shared by every subscriber.
const conns = new Map<string, Conn>();

function streamUrl(filter: StreamFilter): string {
  const q = new URLSearchParams();
  if (filter.ticketId) q.set("ticket_id", filter.ticketId);
  if (filter.projectId) q.set("project_id", filter.projectId);
  const qs = q.toString();
  return `${API_BASE}/stream${qs ? "?" + qs : ""}`;
}

function connect(conn: Conn) {
  const es = new EventSource(conn.url);
  conn.es = es;

  es.onopen = () => {
    conn.failures = 0;
    if (conn.opened) {
      for (const l of [...conn.listeners]) l.onReconnect?.();
    }
    conn.opened = true;
  };

  for (const kind of KINDS) {
    es.addEventListener(kind, (e) => {
      let ev: StreamEvent;
      try {
        ev = JSON.parse((e as MessageEvent<string>).data) as StreamEvent;
      } catch {
        return;
      }
      if (!ev || typeof ev !== "object") return;
      if (!ev.kind) ev.kind = kind;
      for (const l of [...conn.listeners]) l.onEvent(ev);
    });
  }

  es.onerror = () => {
    // EventSource retries by itself while CONNECTING. It gives up (CLOSED) on
    // an HTTP error such as a 502 during a deploy, so re-open with backoff.
    if (es.readyState !== EventSource.CLOSED || conn.es !== es) return;
    conn.failures += 1;
    const delay = Math.min(30_000, 1000 * 2 ** Math.min(conn.failures, 5));
    conn.timer = window.setTimeout(() => {
      conn.timer = undefined;
      if (conn.listeners.size > 0) connect(conn);
    }, delay);
  };
}

export function subscribeStream(filter: StreamFilter, listener: StreamListener): () => void {
  const url = streamUrl(filter);
  let conn = conns.get(url);
  if (!conn) {
    conn = { url, es: null, listeners: new Set(), opened: false, failures: 0, timer: undefined };
    conns.set(url, conn);
    connect(conn);
  }
  conn.listeners.add(listener);
  const c = conn;
  return () => {
    c.listeners.delete(listener);
    if (c.listeners.size > 0) return;
    // Defer the close so a quick unsubscribe/resubscribe keeps the connection.
    window.setTimeout(() => {
      if (c.listeners.size > 0 || conns.get(url) !== c) return;
      if (c.timer !== undefined) window.clearTimeout(c.timer);
      c.es?.close();
      c.es = null;
      conns.delete(url);
    }, 250);
  };
}
