import { type RefObject, useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, Outlet, useLocation, useMatch, useNavigate } from "react-router-dom";
import { logout } from "../api/client";
import type { User } from "../api/types";
import { focusHeading, useFocusHeading, usePageScroll } from "../hooks/navigation";
import { useDismiss, useMediaQuery } from "../hooks/util";
import { COLOR_SCHEMES, setColorScheme, useColorScheme, type ColorScheme } from "../lib/colorScheme";
import { ticketGroup } from "../lib/tickets";
import { ArtifactPanel } from "./ArtifactPanel";
import { ChatPanel } from "./Chat";
import { Footer } from "./Footer";
import { NotificationsBell } from "./NotificationsBell";
import { ProjectScopeProvider, useProjectScope } from "./ProjectScope";
import { ProjectSidebar } from "./ProjectSidebar";
import { Sidebar } from "./Sidebar";
import { TutorialSidebar } from "./TutorialSidebar";
import { Icon } from "./icons";

/** Keep in step with the sidebar breakpoint in app.css. */
const WIDE = "(min-width: 960px)";
const COLLAPSED_KEY = "melechet-ai.sidebar-collapsed";

function readCollapsed(): boolean {
  try {
    return window.localStorage.getItem(COLLAPSED_KEY) === "1";
  } catch {
    return false;
  }
}

export function Layout({ user }: { user: User }) {
  return (
    <ProjectScopeProvider>
      <Shell user={user} />
    </ProjectScopeProvider>
  );
}

function Shell({ user }: { user: User }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const scope = useProjectScope();
  const hasProject = scope.projectId !== undefined;
  const needsYou = (scope.tickets ?? []).filter((t) => ticketGroup(t) === "needs").length;
  const onTutorials = useMatch("/tutorials/*") !== null;
  const mainRef = useRef<HTMLElement>(null);
  usePageTitle(mainRef);
  usePageScroll();
  useFocusHeading(mainRef);

  // Wide screens: the sidebar is a column that can be collapsed to a rail.
  const wide = useMediaQuery(WIDE);
  const [collapsed, setCollapsed] = useState(readCollapsed);
  const toggleCollapsed = useCallback(() => {
    setCollapsed((prev) => {
      try {
        window.localStorage.setItem(COLLAPSED_KEY, prev ? "0" : "1");
      } catch {
        /* storage unavailable: the choice lasts for this visit only */
      }
      return !prev;
    });
  }, []);

  // Narrow screens: the same element is an off-canvas drawer.
  const [drawerWanted, setDrawerWanted] = useState(false);
  const drawerOpen = drawerWanted && !wide;
  const closeDrawer = useCallback(() => setDrawerWanted(false), []);
  const drawerButton = useRef<HTMLButtonElement>(null);
  const sidebar = useRef<HTMLDivElement>(null);

  useEffect(() => {
    setDrawerWanted(false);
  }, [location.key, wide]);

  useEffect(() => {
    if (!drawerOpen) return;
    const nav = sidebar.current;
    const focusable = () =>
      [...(nav?.querySelectorAll<HTMLElement>("a[href], button:not(:disabled), [tabindex='0']") ?? [])].filter(
        (el) => el.getClientRects().length > 0,
      );
    nav?.querySelector<HTMLElement>(".sidebar-close")?.focus();

    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        setDrawerWanted(false);
        return;
      }
      if (e.key !== "Tab") return;
      // Keep keyboard focus inside the drawer while it covers the page.
      const items = focusable();
      if (items.length === 0) return;
      const first = items[0];
      const last = items[items.length - 1];
      const active = document.activeElement;
      if (!nav?.contains(active)) {
        e.preventDefault();
        first.focus();
      } else if (e.shiftKey && active === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && active === last) {
        e.preventDefault();
        first.focus();
      }
    };
    document.addEventListener("keydown", onKey);
    const bodyOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";

    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = bodyOverflow;
      // Hand focus back unless something outside the drawer already took it.
      const active = document.activeElement;
      if (!active || active === document.body || nav?.contains(active)) drawerButton.current?.focus();
    };
  }, [drawerOpen]);

  // The service worker asks an open window to route to a notification's URL.
  useEffect(() => {
    if (!("serviceWorker" in navigator)) return;
    const onMessage = (e: MessageEvent) => {
      const data = e.data as { type?: unknown; url?: unknown } | null;
      if (!data || data.type !== "navigate" || typeof data.url !== "string") return;
      try {
        const url = new URL(data.url, window.location.origin);
        if (url.origin === window.location.origin) navigate(url.pathname + url.search + url.hash);
      } catch {
        /* ignore malformed urls */
      }
    };
    navigator.serviceWorker.addEventListener("message", onMessage);
    return () => navigator.serviceWorker.removeEventListener("message", onMessage);
  }, [navigate]);

  const panelOpen = scope.openArtifact !== undefined || scope.openChat !== undefined;
  // The button's count stands in for the ticket list while that is out of sight.
  const menuLabel = !wide
    ? needsYou > 0
      ? t("nav.openMenuNeedsYou", { count: needsYou })
      : t("nav.openMenu")
    : !collapsed
      ? t("nav.collapseSidebar")
      : needsYou > 0
        ? t("nav.expandSidebarNeedsYou", { count: needsYou })
        : t("nav.expandSidebar");

  return (
    <div className={`app${collapsed ? " app-collapsed" : ""}${panelOpen ? " app-with-artifact" : ""}`}>
      <a
        href="#main"
        className="btn btn-primary skip-link"
        onClick={(e) => {
          // Not a real #link: the address stays as it is.
          e.preventDefault();
          focusHeading(mainRef.current)?.scrollIntoView({ block: "nearest" });
        }}
      >
        {t("nav.skip")}
      </a>
      <header className="topbar">
        <div className="topbar-inner">
          <button
            type="button"
            ref={drawerButton}
            className="icon-btn drawer-btn"
            aria-label={menuLabel}
            title={wide ? menuLabel : undefined}
            aria-expanded={wide ? !collapsed : drawerOpen}
            aria-controls="sidebar"
            onClick={wide ? toggleCollapsed : () => setDrawerWanted(true)}
          >
            <Icon name={wide ? (collapsed ? "sidebarExpand" : "sidebarCollapse") : "menu"} />
            {needsYou > 0 && (
              <span className="count-pill count-pill-accent" aria-hidden="true">
                {needsYou > 99 ? "99+" : needsYou}
              </span>
            )}
          </button>
          <Link to="/" className="brand" aria-label={t("app.home")}>
            <img src="/favicon.svg" alt="" width="34" height="34" />
            <span className="brand-text">
              <span className="brand-name">{t("app.name")}</span>
              <span className="brand-tagline">
                <span lang="he">{t("app.taglineHebrew")}</span> · {t("app.tagline")}
              </span>
            </span>
          </Link>
          <div className="topbar-actions">
            <ColorSchemeButton />
            <NotificationsBell />
            <UserMenu user={user} />
          </div>
        </div>
      </header>
      <div className="shell">
        <Sidebar open={drawerOpen} collapsed={wide && collapsed} onClose={closeDrawer} sidebarRef={sidebar}>
          {hasProject ? <ProjectSidebar onClose={closeDrawer} /> : onTutorials ? <TutorialSidebar /> : null}
        </Sidebar>
        {drawerOpen && <div className="sidebar-backdrop" onClick={closeDrawer} />}
        <div className="content">
          <main className="main" id="main" tabIndex={-1} ref={mainRef}>
            <Outlet />
          </main>
          <Footer />
        </div>
      </div>
      {scope.openArtifact && <ArtifactPanel artifact={scope.openArtifact} onClose={scope.closePanel} />}
      {scope.openChat !== undefined && <ChatPanel channel={scope.openChat} onClose={scope.closePanel} />}
    </div>
  );
}

const SCHEME_ICONS: Record<ColorScheme, string> = {
  // Half-filled circle: follows the device.
  auto: "M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18Zm0 2v14a7 7 0 0 1 0-14Z",
  // Sun.
  light:
    "M12 8a4 4 0 1 0 0 8a4 4 0 1 0 0-8Zm0-6v3m0 14v3M2 12h3m14 0h3M4.9 4.9l2.1 2.1m10 10l2.1 2.1M4.9 19.1l2.1-2.1m10-10l2.1-2.1",
  // Moon.
  dark: "M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5Z",
};

/**
 * Names the browser tab after the page: its heading, then the app's name, so
 * open tabs and history can be told apart. Pages fill their heading in when
 * their data arrives, so it is read again on every change under <main>.
 * Status badges and "?" explanations in a heading are left out of the tab title.
 */
function usePageTitle(main: RefObject<HTMLElement | null>) {
  const { t } = useTranslation();
  useEffect(() => {
    const el = main.current;
    if (!el) return;
    const app = t("app.name");
    const update = () => {
      const h1 = el.querySelector("h1");
      let text = "";
      if (h1) {
        const copy = h1.cloneNode(true) as HTMLElement;
        // Badges and a "?" with its hidden explanation are not part of the title.
        copy.querySelectorAll(".badge, .info-tip").forEach((b) => b.remove());
        text = (copy.textContent ?? "").replace(/\s+/g, " ").trim();
      }
      const title = text && text !== app ? `${text} · ${app}` : app;
      if (document.title !== title) document.title = title;
    };
    update();
    const watch = new MutationObserver(update);
    watch.observe(el, { childList: true, subtree: true, characterData: true });
    return () => watch.disconnect();
  }, [main, t]);
}

/** Cycles Auto, Light, Dark; the label says which is on and which comes next. */
function ColorSchemeButton() {
  const { t } = useTranslation();
  const current = useColorScheme();
  const next = COLOR_SCHEMES[(COLOR_SCHEMES.indexOf(current) + 1) % COLOR_SCHEMES.length]!;
  const name = (s: ColorScheme) =>
    s === "auto" ? `${t("colorScheme.auto")} (${t("colorScheme.autoHint")})` : t(`colorScheme.${s}`);
  const label = t("colorScheme.button", { current: name(current), next: name(next) });
  return (
    <button type="button" className="icon-btn" aria-label={label} title={label} onClick={() => setColorScheme(next)}>
      <svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true">
        <path
          d={SCHEME_ICONS[current]}
          fill={current === "light" ? "none" : "currentColor"}
          fillRule="evenodd"
          stroke="currentColor"
          strokeWidth="1.7"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
    </button>
  );
}

function UserMenu({ user }: { user: User }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  useDismiss(wrap, open, () => setOpen(false));
  const initial = (user.name || user.email || "?").trim().charAt(0).toUpperCase();

  const signOut = async () => {
    setBusy(true);
    try {
      await logout();
    } finally {
      window.location.reload();
    }
  };

  return (
    <div className="popover-wrap" ref={wrap}>
      <button
        type="button"
        className="avatar"
        aria-label={t("account.label")}
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
      >
        {initial}
      </button>
      {open && (
        <div className="popover user-panel" role="dialog" aria-label={t("account.label")}>
          <div className="user-id">
            <strong>{user.name}</strong>
            <span className="muted">{user.email}</span>
          </div>
          <Link to="/settings" className="btn" onClick={() => setOpen(false)}>
            {t("account.settings")}
          </Link>
          <Link to="/shared" className="btn" onClick={() => setOpen(false)}>
            {t("account.sharedWithMe")}
          </Link>
          {user.is_admin && (
            <Link to="/admin" className="btn" onClick={() => setOpen(false)}>
              {t("account.admin")}
            </Link>
          )}
          <button type="button" className="btn" disabled={busy} onClick={() => void signOut()}>
            {busy ? t("account.signingOut") : t("account.signOut")}
          </button>
        </div>
      )}
    </div>
  );
}
