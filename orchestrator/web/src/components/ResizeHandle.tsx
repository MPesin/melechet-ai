import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from "react";

/** Room always left for the page, between the sidebar and a side panel. */
export const PAGE_MIN = 420;

/** CSS properties to set on the page; undefined leaves one to the stylesheet. */
type Properties = Record<string, string | undefined>;

function readSize(key: string): number | undefined {
  try {
    const n = Number(window.localStorage.getItem(key));
    return Number.isFinite(n) && n !== 0 ? n : undefined;
  } catch {
    return undefined;
  }
}

/**
 * A size the person chose by dragging, in px, remembered under `key`.
 * `publish` turns it (undefined: the usual one) into CSS properties, keeping it
 * sensible for the window; it must be a stable function. It runs again when
 * the window, or the element that `beside` selects, changes size.
 */
export function useStoredSize(key: string, publish: (px: number | undefined) => Properties, beside?: string) {
  const [size, setSize] = useState<number | undefined>(() => readSize(key));
  useEffect(() => {
    const root = document.documentElement;
    let names: string[] = [];
    const apply = () => {
      const properties = publish(size);
      names = Object.keys(properties);
      for (const [name, value] of Object.entries(properties)) {
        if (value === undefined) root.style.removeProperty(name);
        else root.style.setProperty(name, value);
      }
    };
    apply();
    window.addEventListener("resize", apply);
    const el = beside ? document.querySelector(beside) : null;
    const watch = el ? new ResizeObserver(apply) : undefined;
    if (el) watch?.observe(el);
    return () => {
      window.removeEventListener("resize", apply);
      watch?.disconnect();
      for (const name of names) root.style.removeProperty(name);
    };
  }, [size, publish, beside]);

  return useCallback(
    (px: number | undefined) => {
      const n = px === undefined ? undefined : Math.round(px) || undefined;
      setSize(n);
      try {
        if (n === undefined) window.localStorage.removeItem(key);
        else window.localStorage.setItem(key, String(n));
      } catch {
        /* storage unavailable: the size lasts for this visit only */
      }
    },
    [key],
  );
}

/**
 * The draggable edge of the box it sits in (its parent, which must be
 * positioned). It says where the edge should go; the owner decides what that
 * does to the box. Arrow keys move it too; Home and a double click put it back
 * in its usual place.
 */
export function ResizeHandle({
  edge,
  label,
  hint,
  onMove,
}: {
  /** The side of the box that moves. */
  edge: "left" | "right";
  label: string;
  hint: string;
  /** Where the edge should be, in px from the window's left, or undefined for its usual place. */
  onMove: (x: number | undefined) => void;
}) {
  const handle = useRef<HTMLDivElement>(null);
  const [dragging, setDragging] = useState(false);
  const [now, setNow] = useState(0);
  const place = () => handle.current?.parentElement?.getBoundingClientRect()[edge] ?? 0;

  // The box may move without changing size, so look after every render too,
  // once the new place is applied.
  useEffect(() => {
    const frame = requestAnimationFrame(() => setNow(Math.round(place())));
    return () => cancelAnimationFrame(frame);
  });

  const onKey = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.key === "ArrowRight") onMove(place() + 40);
    else if (e.key === "ArrowLeft") onMove(place() - 40);
    else if (e.key === "Home") onMove(undefined);
    else return;
    e.preventDefault();
  };

  return (
    <div
      ref={handle}
      className={`resize-handle resize-handle-${edge}${dragging ? " resizing" : ""}`}
      role="separator"
      aria-orientation="vertical"
      aria-label={label}
      aria-valuenow={now}
      aria-valuemin={0}
      aria-valuemax={window.innerWidth}
      aria-valuetext={`${now} px`}
      title={hint}
      tabIndex={0}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        setDragging(true);
      }}
      onPointerMove={(e: ReactPointerEvent<HTMLDivElement>) => {
        if (dragging) onMove(e.clientX);
      }}
      onPointerUp={() => setDragging(false)}
      onPointerCancel={() => setDragging(false)}
      onDoubleClick={() => onMove(undefined)}
      onKeyDown={onKey}
    />
  );
}
