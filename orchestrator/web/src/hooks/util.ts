import { useCallback, useEffect, useId, useRef, useState, type RefObject } from "react";
import { errorMessage } from "../api/client";
import { useBlocker } from "react-router-dom";
import { useConfirm, type Question } from "../components/Confirm";

/** A stable function that runs `fn` once, `ms` after the last call. */
export function useDebounced(fn: () => void, ms: number): () => void {
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  return useCallback(() => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => fnRef.current(), ms);
  }, [ms]);
}

/** Re-render on an interval, for relative times and running durations. */
export function useNow(intervalMs = 30_000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(t);
  }, [intervalMs]);
  return now;
}

/** Close a popover on outside click or Escape. */
export function useDismiss(ref: RefObject<HTMLElement | null>, open: boolean, close: () => void) {
  const closeRef = useRef(close);
  closeRef.current = close;
  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => {
      if (ref.current && e.target instanceof Node && !ref.current.contains(e.target)) closeRef.current();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") closeRef.current();
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [ref, open]);
}

/** Track one in-flight mutation: busy flag plus the server's error string. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const run = useCallback(async <T,>(fn: () => Promise<T>): Promise<T | undefined> => {
    setBusy(true);
    setError(undefined);
    try {
      return await fn();
    } catch (e) {
      if (alive.current) setError(errorMessage(e));
      return undefined;
    } finally {
      if (alive.current) setBusy(false);
    }
  }, []);

  return { busy, error, run, clearError: useCallback(() => setError(undefined), []) };
}

/** Track a CSS media query, e.g. to tell the drawer layout from the wide one. */
export function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const mq = window.matchMedia(query);
    const onChange = () => setMatches(mq.matches);
    onChange();
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [query]);
  return matches;
}

/**
 * Ask before leaving a page that holds unsaved input: in-app navigation
 * (links, tabs, back) gets the app's confirmation, and closing or reloading
 * the tab gets the browser's own warning (the only one a page may show
 * there). Pass `false` once the input is saved, or use `allowNext` right
 * before a navigation that should go through.
 */
export function useLeaveGuard(dirty: boolean, question: Question) {
  const allow = useRef(false);
  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      dirty && !allow.current && currentLocation.pathname !== nextLocation.pathname,
  );
  const confirm = useConfirm();
  const latest = useRef({ blocker, question });
  latest.current = { blocker, question };
  const asking = useRef(false);
  const blocked = blocker.state === "blocked";

  useEffect(() => {
    if (!blocked || asking.current) return;
    asking.current = true;
    void confirm({ danger: true, ...latest.current.question }).then((ok) => {
      asking.current = false;
      const b = latest.current.blocker;
      if (b.state !== "blocked") return;
      if (ok) b.proceed();
      else b.reset();
    });
  }, [blocked, confirm]);

  useEffect(() => {
    if (!dirty) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);

  return {
    allowNext: useCallback(() => {
      allow.current = true;
    }, []),
  };
}

/**
 * A form's send button stays enabled. Pressing it while something is missing
 * shows why (put `note` and `id` in a MissingNote, beside the button or under
 * the field) and focuses the field to fill, instead of a greyed-out button
 * that gives no reason. The field is marked too: aria-invalid, described by
 * the note, until the person types in it or the reason changes.
 */
export function useMissing(reason: string | undefined) {
  const id = useId();
  const [tried, setTried] = useState(false);
  const marked = useRef<{ field: HTMLElement; ours: boolean } | null>(null);

  const described = (field: HTMLElement) => (field.getAttribute("aria-describedby") ?? "").split(/\s+/).filter(Boolean);
  const unmark = useCallback(() => {
    const m = marked.current;
    if (!m) return;
    marked.current = null;
    m.field.removeEventListener("input", unmark);
    // A field that says itself whether it is valid keeps saying so.
    if (m.ours) m.field.removeAttribute("aria-invalid");
    const rest = described(m.field).filter((x) => x !== id);
    if (rest.length > 0) m.field.setAttribute("aria-describedby", rest.join(" "));
    else m.field.removeAttribute("aria-describedby");
  }, [id]);
  const assert = (m: { field: HTMLElement }) => {
    if (m.field.getAttribute("aria-invalid") !== "true") m.field.setAttribute("aria-invalid", "true");
    const ids = described(m.field);
    if (!ids.includes(id)) m.field.setAttribute("aria-describedby", [...ids, id].join(" "));
  };

  // Once nothing is missing the attempt is over: a form emptied again later
  // (after sending, or reopened) does not greet the person with the note.
  useEffect(() => {
    unmark();
    if (!reason) setTried(false);
  }, [reason, unmark]);
  useEffect(() => unmark, [unmark]);
  // React may rewrite an aria-describedby of the field's own: put ours back.
  useEffect(() => {
    if (marked.current?.field.isConnected) assert(marked.current);
  });

  return {
    /** For the MissingNote, so the marked field is described by it. */
    id,
    note: tried ? reason : undefined,
    /** True when the form may be sent; otherwise shows the reason. */
    check: (field?: HTMLElement | null): boolean => {
      if (!reason) return true;
      setTried(true);
      unmark();
      if (field) {
        marked.current = { field, ours: field.getAttribute("aria-invalid") !== "true" };
        assert(marked.current);
        field.addEventListener("input", unmark);
        field.focus();
      }
      return false;
    },
    reset: () => {
      unmark();
      setTried(false);
    },
  };
}
