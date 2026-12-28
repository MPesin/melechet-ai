import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, errorMessage } from "../../api/client";
import type { Run, RunEvent } from "../../api/types";
import { formatClock, humanize, pretty } from "../../lib/format";
import { Empty, ErrorNote, Loading } from "../ui";

export type RunEventSource = (listener: (ev: RunEvent) => void) => () => void;

function merge(prev: RunEvent[], incoming: RunEvent[]): RunEvent[] {
  if (incoming.length === 0) return prev;
  const byId = new Map<number, RunEvent>();
  for (const e of prev) byId.set(e.id, e);
  for (const e of incoming) byId.set(e.id, e);
  return [...byId.values()].sort((a, b) => a.seq - b.seq || a.id - b.id);
}

/** Fetch every event after `after`, following the cursor in case the server pages. */
async function fetchEvents(runId: string, after: number | undefined): Promise<RunEvent[]> {
  const out: RunEvent[] = [];
  let cursor = after;
  for (let page = 0; page < 200; page++) {
    const batch = await api.listRunEvents(runId, cursor);
    if (batch.length === 0) break;
    out.push(...batch);
    const max = batch.reduce((m, e) => Math.max(m, e.id), 0);
    if (cursor !== undefined && max <= cursor) break;
    cursor = max;
  }
  return out;
}

type Props = {
  run: Run;
  /** Live `run_event`s from the ticket stream. */
  subscribe: RunEventSource;
  /** Increments each time the stream reconnects. */
  reconnects: number;
};

export function Transcript({ run, subscribe, reconnects }: Props) {
  const { t } = useTranslation("tickets");
  const [events, setEvents] = useState<RunEvent[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState<string>();
  const lastId = useRef<number | undefined>(undefined);
  const box = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const runId = run.id;

  const add = useCallback((incoming: RunEvent[]) => {
    for (const e of incoming) {
      if (lastId.current === undefined || e.id > lastId.current) lastId.current = e.id;
    }
    setEvents((prev) => merge(prev, incoming));
  }, []);

  // Initial load, with live events merged in as they arrive.
  useEffect(() => {
    let alive = true;
    setEvents([]);
    setLoaded(false);
    setError(undefined);
    lastId.current = undefined;
    stick.current = true;

    const unsubscribe = subscribe((ev) => {
      if (ev.run_id === runId) add([ev]);
    });
    fetchEvents(runId, undefined).then(
      (list) => {
        if (!alive) return;
        add(list);
        setLoaded(true);
      },
      (e) => {
        if (!alive) return;
        setError(errorMessage(e));
        setLoaded(true);
      },
    );
    return () => {
      alive = false;
      unsubscribe();
    };
  }, [runId, subscribe, add]);

  // Catch up after a stream reconnect and when the run finishes.
  const catchUpKey = `${reconnects}:${run.status}`;
  const firstKey = useRef(catchUpKey);
  useEffect(() => {
    if (firstKey.current === catchUpKey) return;
    firstKey.current = catchUpKey;
    let alive = true;
    fetchEvents(runId, lastId.current).then(
      (list) => {
        if (alive) add(list);
      },
      () => {
        /* the next reconnect or status change retries */
      },
    );
    return () => {
      alive = false;
    };
  }, [catchUpKey, runId, add]);

  useLayoutEffect(() => {
    const el = box.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [events.length]);

  const retry = () => {
    setError(undefined);
    fetchEvents(runId, lastId.current).then(add, (e) => setError(errorMessage(e)));
  };

  return (
    <div
      className="transcript"
      ref={box}
      onScroll={(e) => {
        const el = e.currentTarget;
        stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
      }}
    >
      {!loaded && events.length === 0 && <Loading label={t("transcript.loading")} />}
      {error && <ErrorNote message={error} onRetry={retry} />}
      {loaded && !error && events.length === 0 && (
        <Empty title={t("transcript.noEvents")}>
          {run.status === "queued" ? t("transcript.notStarted") : t("transcript.nothingRecorded")}
        </Empty>
      )}
      {events.map((e) => (
        <EventRow key={e.id} event={e} />
      ))}
      {run.status === "running" && events.length > 0 && (
        <div className="ev ev-live muted small" role="status">
          <span className="spinner" aria-hidden="true" /> {t("transcript.live")}
        </div>
      )}
    </div>
  );
}

function preview(value: unknown, max = 90): string {
  let s: string;
  if (typeof value === "string") s = value;
  else {
    try {
      s = JSON.stringify(value) ?? "";
    } catch {
      s = String(value);
    }
  }
  s = s.replace(/\s+/g, " ").trim();
  return s.length > max ? s.slice(0, max - 1) + "…" : s;
}

function EventRow({ event }: { event: RunEvent }) {
  const { t } = useTranslation("tickets");
  const p = event.payload;
  const time = <time className="ev-time muted">{formatClock(event.ts)}</time>;

  switch (event.type) {
    case "agent.message": {
      const text = typeof p.text === "string" ? p.text : pretty(p);
      return (
        <div className="ev ev-message">
          {time}
          <div className="ev-text">{text}</div>
        </div>
      );
    }
    case "tool.call": {
      const name = typeof p.name === "string" ? p.name : t("transcript.toolFallback");
      const hasInput = p.input !== undefined && p.input !== null;
      return (
        <details className="ev ev-tool">
          <summary>
            {time}
            <span className="ev-kind">{t("transcript.tool")}</span>
            <span className="mono ev-name">{name}</span>
            {hasInput && <span className="ev-preview mono muted">{preview(p.input)}</span>}
          </summary>
          <pre className="pre">{hasInput ? pretty(p.input) : t("transcript.noInput")}</pre>
        </details>
      );
    }
    case "tool.result": {
      const isError = p.isError === true;
      const output = p.output;
      const empty = output === undefined || output === null || output === "";
      return (
        <details className={`ev ev-result${isError ? " ev-error" : ""}`}>
          <summary>
            {time}
            <span className="ev-kind">{isError ? t("transcript.toolError") : t("transcript.result")}</span>
            {!empty && <span className="ev-preview mono muted">{preview(output)}</span>}
          </summary>
          <pre className="pre">{empty ? t("transcript.noOutput") : pretty(output)}</pre>
        </details>
      );
    }
    case "run.started":
      return (
        <div className="ev ev-marker muted small">
          {time}
          <span>{t("transcript.runStarted")}</span>
        </div>
      );
    case "run.completed":
      return (
        <div className="ev ev-summary">
          <div className="ev-summary-head">
            {time}
            <strong>{t("transcript.runCompleted")}</strong>
          </div>
          <PayloadSummary payload={p} />
        </div>
      );
    default:
      return (
        <details className="ev ev-tool">
          <summary>
            {time}
            <span className="ev-kind">{event.type}</span>
          </summary>
          <pre className="pre">{pretty(p)}</pre>
        </details>
      );
  }
}

/** The shape of a run.completed payload is not specified: show whatever it carries. */
function PayloadSummary({ payload }: { payload: Record<string, unknown> }) {
  const entries = Object.entries(payload).filter(([, v]) => v !== null && v !== undefined && v !== "");
  if (entries.length === 0) return null;
  return (
    <dl className="kv">
      {entries.map(([k, v]) => (
        <div className="kv-pair" key={k}>
          <dt>{humanize(k)}</dt>
          <dd>
            {typeof v === "object" ? <pre className="pre">{pretty(v)}</pre> : <span className="ev-text">{String(v)}</span>}
          </dd>
        </div>
      ))}
    </dl>
  );
}
