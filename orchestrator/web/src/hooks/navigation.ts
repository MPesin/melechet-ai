import { useEffect, useLayoutEffect, useRef, type RefObject } from "react";
import { useLocation, useNavigationType } from "react-router-dom";

/**
 * Pages load their data after they open, so the place to scroll to, or the
 * heading to focus, may not exist yet. Both hooks keep trying for a while and
 * stop the moment the person does anything themselves.
 */
const SCROLL_FOR_MS = 5_000;
const FOCUS_FOR_MS = 10_000;

const MODIFIERS = new Set(["Shift", "Control", "Alt", "Meta"]);

/** Calls `fn` when the person takes over: a key, a press, or scrolling. */
function onTakeOver(fn: () => void): () => void {
  const onKey = (e: KeyboardEvent) => {
    if (!MODIFIERS.has(e.key)) fn();
  };
  const events = ["pointerdown", "wheel", "touchmove"] as const;
  window.addEventListener("keydown", onKey, true);
  for (const e of events) window.addEventListener(e, fn, { capture: true, passive: true });
  return () => {
    window.removeEventListener("keydown", onKey, true);
    for (const e of events) window.removeEventListener(e, fn, true);
  };
}

const POSITIONS_KEY = "melechet-ai.scroll";
/** History entries whose position is kept over a reload. */
const POSITIONS_KEPT = 200;

function readPositions(): Record<string, number> {
  try {
    const v: unknown = JSON.parse(window.sessionStorage.getItem(POSITIONS_KEY) ?? "{}");
    const kept = v && typeof v === "object" ? (v as Record<string, number>) : {};
    // An address opened afresh (typed, a link from outside) gets the same
    // "default" key as any first entry: it starts at its top, unlike a reload.
    const [load] = window.performance.getEntriesByType("navigation") as PerformanceNavigationTiming[];
    if (load?.type === "navigate") {
      for (const k of Object.keys(kept)) if (k.startsWith("default ")) delete kept[k];
    }
    return kept;
  } catch {
    return {};
  }
}

/**
 * Where a page is scrolled to: a new page starts at its top, Back, Forward and
 * reload return to where the person was, and a #link goes to its section.
 *
 * React Router's ScrollRestoration is not used: it sets the position once, as
 * the page opens, when a page that loads its data has not got its height yet,
 * so Back would land at the top of every ticket. This keeps at it until the
 * content has arrived or the person scrolls.
 */
export function usePageScroll() {
  const { pathname, hash, key } = useLocation();
  const how = useNavigationType();
  const positions = useRef<Record<string, number>>(undefined);
  positions.current ??= readPositions();
  const here = `${key} ${pathname}`;
  const current = useRef(here);
  const lastPath = useRef<string>(undefined);
  const settling = useRef(false);

  useEffect(() => {
    window.history.scrollRestoration = "manual";
    const onScroll = () => {
      if (!settling.current) positions.current![current.current] = window.scrollY;
    };
    const onLeave = () => {
      try {
        const kept = Object.entries(positions.current!).slice(-POSITIONS_KEPT);
        window.sessionStorage.setItem(POSITIONS_KEY, JSON.stringify(Object.fromEntries(kept)));
      } catch {
        /* storage unavailable: a reload starts at the top */
      }
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("pagehide", onLeave);
    return () => {
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("pagehide", onLeave);
      window.history.scrollRestoration = "auto";
    };
  }, []);

  useLayoutEffect(() => {
    current.current = here;
    const newPath = lastPath.current !== pathname;
    lastPath.current = pathname;

    const saved = how === "POP" ? positions.current![here] : undefined;
    const id = decodeURIComponent(hash.slice(1));
    let apply: () => void;
    if (saved !== undefined) {
      apply = () => {
        if (Math.abs(window.scrollY - saved) > 1) window.scrollTo(0, saved);
      };
    } else if (id) {
      if (newPath) window.scrollTo(0, 0);
      apply = () => document.getElementById(id)?.scrollIntoView({ block: "start" });
    } else {
      // Only the query changed (a filter, a selected run): stay where we are.
      if (newPath) window.scrollTo(0, 0);
      return;
    }

    settling.current = true;
    apply();
    const watch = new ResizeObserver(apply);
    watch.observe(document.body);
    // A page may scroll to its own #section as it loads; Back still wins.
    if (saved !== undefined) window.addEventListener("scroll", apply, { passive: true });
    const end = (keep: boolean) => {
      watch.disconnect();
      window.removeEventListener("scroll", apply);
      window.clearTimeout(timer);
      release();
      if (keep && settling.current) positions.current![here] = window.scrollY;
      settling.current = false;
    };
    const stop = () => end(true);
    const timer = window.setTimeout(stop, SCROLL_FOR_MS);
    const release = onTakeOver(stop);
    // Leaving for another page: the window already shows that page, so its
    // position is not this one's.
    return () => end(false);
    // `here` holds the key and path; `how` and `hash` belong to the same location.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [here]);
}

/** The tabs of one ticket are one page: its heading stays, and so does focus. */
function pageOf(pathname: string): string {
  return pathname.replace(/^(\/tickets\/[^/]+)\/history\/?$/, "$1");
}

/** The heading of the page in `main`, made focusable from code (not by Tab). */
export function focusHeading(main: HTMLElement | null): HTMLElement | null {
  const target = main?.querySelector<HTMLElement>("h1") ?? main;
  if (!target) return null;
  target.tabIndex = -1;
  target.focus({ preventScroll: true });
  return target;
}

/**
 * Moves focus to the heading of a page that was just opened, so a screen
 * reader announces it and Tab continues from there. Not on the first load, nor
 * for a #link, which names its own place. A heading that arrives with the
 * page's data is waited for; focus that the person, or the page itself, has
 * put somewhere else is left alone.
 */
export function useFocusHeading(main: RefObject<HTMLElement | null>) {
  const { pathname, hash } = useLocation();
  const page = pageOf(pathname);
  const lastPage = useRef(page);
  const toSection = hash !== "";

  useEffect(() => {
    if (lastPage.current === page) return;
    lastPage.current = page;
    const el = main.current;
    if (!el || toSection) return;

    // What holds focus with nobody having moved it: at first the link that was
    // followed, later the heading put in focus here.
    let ours: Element | null = document.activeElement;
    let soon: number | undefined;
    const focus = () => {
      const active = document.activeElement;
      if (active && active !== document.body && active !== ours) return stop();
      const h1 = el.querySelector("h1");
      if (!h1 || h1 === active) return;
      ours = focusHeading(el);
    };
    // Wait for the page to stop changing: moving between two tickets shows the
    // old heading for a moment, and a loading page gets its heading later.
    const later = () => {
      window.clearTimeout(soon);
      soon = window.setTimeout(focus, 60);
    };
    const watch = new MutationObserver(later);
    watch.observe(el, { childList: true, subtree: true });
    const stop = () => {
      watch.disconnect();
      window.clearTimeout(soon);
      window.clearTimeout(timer);
      release();
    };
    const timer = window.setTimeout(stop, FOCUS_FOR_MS);
    const release = onTakeOver(stop);
    later();
    return stop;
    // A #link on the page just opened is part of the same navigation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page, main]);
}
