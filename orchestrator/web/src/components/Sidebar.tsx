import type { ReactNode, Ref } from "react";
import { useTranslation } from "react-i18next";
import { Link, useLocation } from "react-router-dom";
import { Icon, type IconName } from "./icons";
import { PAGE_MIN, ResizeHandle, useStoredSize } from "./ResizeHandle";

const LINE_KEY = "melechet-ai.sidebar-line";
const MIN_WIDTH = 220;
const MAX_WIDTH = 480;

/** The sidebar's usual width, and the empty space beside the frame on a wide window (see --frame-gap in app.css). */
function usualFrame() {
  const css = getComputedStyle(document.documentElement);
  const width = parseFloat(css.getPropertyValue("--sidebar-w"));
  const content = parseFloat(css.getPropertyValue("--content-w"));
  // Not clientWidth: that can include the space kept free for the scrollbar.
  const page = document.documentElement.getBoundingClientRect().width;
  const gap = Math.max(0, (page - width - content - 48) / 2);
  return { width, gap };
}

/** How far the line between the sidebar and the page may be from its usual place: left is negative. */
function clampOffset(offset: number): number {
  const { width, gap } = usualFrame();
  // Never a big share of a small window, so a side panel still fits beside the page.
  let most = Math.min(MAX_WIDTH, window.innerWidth * 0.3) - width;
  // With a panel open, the page between the two keeps its room.
  const panel = document.querySelector(".artifact-panel")?.getBoundingClientRect();
  if (panel && panel.left > 0) most = Math.min(most, panel.left - PAGE_MIN - gap - width);
  return Math.round(Math.max(MIN_WIDTH - width - gap, Math.min(offset, most)));
}

/**
 * Left of its usual place the line pushes the sidebar along, as it is, into
 * the empty space beside it, and the page grows; the sidebar gets narrower
 * only once it is at the window's edge. To the right it gets wider.
 */
function publishLine(offset: number | undefined) {
  if (offset === undefined) {
    return { "--sidebar-now": undefined, "--sidebar-shift": undefined, "--page-grow": undefined };
  }
  const { width, gap } = usualFrame();
  const by = clampOffset(offset);
  const shift = Math.min(gap, Math.max(0, -by));
  return {
    "--sidebar-now": `${width + by + shift}px`,
    "--sidebar-shift": `${shift}px`,
    "--page-grow": `${Math.max(0, -by)}px`,
  };
}

/** The main menu, and the addresses that belong to each entry besides its own. */
const MENU = [
  { to: "/", icon: "projects", label: "nav.projects", within: /^\/(projects|tickets)\// },
  { to: "/fleet", icon: "fleet", label: "nav.fleet", within: /^\/fleet\// },
  { to: "/usage", icon: "usage", label: "nav.usage", within: /^\/usage\// },
  { to: "/schedules", icon: "schedules", label: "nav.schedules", within: /^\/(schedules|schedule-runs)\// },
  { to: "/tutorials", icon: "tutorials", label: "nav.tutorials", within: /^\/tutorials\// },
] as const satisfies readonly { to: string; icon: IconName; label: string; within: RegExp }[];

type Props = {
  /** Narrow screens: the drawer is on screen. */
  open: boolean;
  /** Wide screens: reduced to a rail with the menu's icons. */
  collapsed: boolean;
  onClose: () => void;
  sidebarRef: Ref<HTMLDivElement>;
  /** What belongs to the page, under the menu: a project's navigation, the tutorials. */
  children?: ReactNode;
};

/**
 * The sidebar of every signed-in page: the main menu, then what belongs to the
 * page. A left column on wide screens, which the button in the top bar reduces
 * to a rail of the menu's icons; an off-canvas drawer on narrow ones (see the
 * sidebar rules in app.css).
 */
export function Sidebar({ open, collapsed, onClose, sidebarRef, children }: Props) {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const setOffset = useStoredSize(LINE_KEY, publishLine);
  return (
    <div
      id="sidebar"
      ref={sidebarRef}
      className={`sidebar${open ? " sidebar-open" : ""}`}
      {...(open ? { role: "dialog", "aria-modal": true, "aria-label": t("nav.menu") } : {})}
      onClick={(e) => {
        // Any link in here navigates, which should put the drawer away.
        if (e.target instanceof Element && e.target.closest("a")) onClose();
      }}
    >
      <div className="sidebar-top">
        <span className="eyebrow">{t("nav.menu")}</span>
        <button type="button" className="icon-btn sidebar-close" aria-label={t("nav.closeMenu")} onClick={onClose}>
          <Icon name="close" />
        </button>
      </div>

      <nav className="sidebar-menu" aria-label={t("nav.label")}>
        <ul>
          {MENU.map((m) => (
            <li key={m.to}>
              <Link
                to={m.to}
                className="sidebar-link"
                // The page itself, or the part of the app a deeper page belongs to.
                aria-current={pathname === m.to ? "page" : m.within.test(pathname) ? "true" : undefined}
                title={collapsed ? t(m.label) : undefined}
              >
                <Icon name={m.icon} size={18} />
                <span className="sidebar-menu-label">{t(m.label)}</span>
              </Link>
            </li>
          ))}
        </ul>
      </nav>

      {children && <div className="sidebar-scroll">{children}</div>}
      {!open && !collapsed && (
        <ResizeHandle
          edge="right"
          label={t("nav.resizeSidebar")}
          hint={t("sidePanel.resizeHint")}
          onMove={(x) => {
            const { width, gap } = usualFrame();
            setOffset(x === undefined ? undefined : clampOffset(x - gap - width));
          }}
        />
      )}
    </div>
  );
}
