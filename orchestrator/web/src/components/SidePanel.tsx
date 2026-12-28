import { useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Icon } from "./icons";
import { PAGE_MIN, ResizeHandle, useStoredSize } from "./ResizeHandle";

const WIDTH_KEY = "melechet-ai.artifact-width";
const MIN_WIDTH = 320;

function clampWidth(px: number): number {
  // The panel only sits beside the page where the sidebar is a column.
  // On a wide window the sidebar stands in from the edge: measure to its right side.
  const sidebar = document.getElementById("sidebar")?.getBoundingClientRect().right ?? 0;
  return Math.round(Math.max(MIN_WIDTH, Math.min(px, window.innerWidth - Math.max(0, sidebar) - PAGE_MIN)));
}

/** Published as --artifact-w, so the page narrows to match. */
function publishWidth(px: number | undefined) {
  return { "--artifact-w": px === undefined ? undefined : `${clampWidth(px)}px` };
}

/** Whether focus can be put on `el`: still in the page and not hidden away. */
function canFocus(el: HTMLElement | null): el is HTMLElement {
  return (
    !!el && el.isConnected && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== "hidden"
  );
}

/**
 * The pane beside the page (covering it on narrow screens) that shows an
 * artifact or a chat. Resizable from its left edge; Escape closes it.
 */
export function SidePanel({
  label,
  focusKey,
  title,
  actions,
  onClose,
  children,
}: {
  label: string;
  /** Changes when the panel shows something else, to move focus to it. */
  focusKey: string;
  title: ReactNode;
  actions?: ReactNode;
  onClose: () => void;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const panel = useRef<HTMLElement>(null);
  // .content starts where the sidebar ends, wherever that has been dragged to.
  const setWidth = useStoredSize(WIDTH_KEY, publishWidth, ".content");

  // The control that opened the panel, to give focus back to when it closes.
  const opener = useRef<HTMLElement | null>(null);

  // Opened, or showing something else: what was pressed for it has the focus.
  // Read before the panel's content (the chat's message box) asks for it.
  useLayoutEffect(() => {
    const from = document.activeElement;
    if (from instanceof HTMLElement && from !== document.body && !panel.current?.contains(from)) {
      opener.current = from;
    }
  }, [focusKey]);

  useEffect(() => {
    panel.current?.focus();
  }, [focusKey]);

  useEffect(() => {
    const el = panel.current;
    return () => {
      // Closed. If another panel is taking this one's place, the control that
      // opened it has the focus already and keeps it.
      const active = document.activeElement;
      if (active && active !== document.body && !el?.contains(active)) return;
      // The opener may be gone, or put away in the phone's drawer: then the
      // menu button that leads back to it, then the page.
      const back = [opener.current, document.querySelector<HTMLElement>(".drawer-btn")].find(canFocus);
      if (back) back.focus();
      else document.getElementById("main")?.focus();
    };
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !e.defaultPrevented && !document.fullscreenElement) onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <aside className="artifact-panel" aria-label={label} tabIndex={-1} ref={panel}>
      <ResizeHandle
        edge="left"
        label={t("sidePanel.resize")}
        hint={t("sidePanel.resizeHint")}
        onMove={(x) => {
          const right = panel.current?.getBoundingClientRect().right ?? window.innerWidth;
          setWidth(x === undefined ? undefined : clampWidth(right - x));
        }}
      />
      <header className="artifact-head">
        <div className="artifact-title">{title}</div>
        <div className="artifact-actions">
          {actions}
        </div>
        <button type="button" className="icon-btn artifact-close" aria-label={t("sidePanel.close")} onClick={onClose}>
          <Icon name="close" />
        </button>
      </header>
      {children}
    </aside>
  );
}
