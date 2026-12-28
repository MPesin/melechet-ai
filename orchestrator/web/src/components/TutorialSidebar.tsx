import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useLocation, useMatch } from "react-router-dom";
import { useTutorials } from "../hooks/useTutorials";
import { markdownHeadings } from "../lib/markdown";
import { Icon } from "./icons";

/** The tutorial pages' part of the sidebar: every tutorial, the open one marked. */
export function TutorialSidebar() {
  const { t } = useTranslation("tutorials");
  const { list } = useTutorials();
  const { hash } = useLocation();
  const id = useMatch("/tutorials/:id")?.params.id;
  const open = list?.find((x) => x.id === id);
  const sections = open ? markdownHeadings(open.body).map((s) => s.id) : [];
  const section = useSectionInView(sections, open?.id, hash ? decodeURIComponent(hash.slice(1)) : undefined);

  // Arriving at a tutorial far down the list: bring its row into view.
  const nav = useRef<HTMLElement>(null);
  const current = open?.id;
  useEffect(() => {
    const row = nav.current?.querySelector('[aria-current="page"]')?.closest("li");
    const box = nav.current?.closest(".sidebar-scroll");
    if (!row || !box) return;
    const r = row.getBoundingClientRect();
    const b = box.getBoundingClientRect();
    if (r.top < b.top || r.bottom > b.bottom) box.scrollTop += r.top - b.top - 8;
  }, [current]);

  if (!list) return null;
  return (
    <nav className="sidebar-section" aria-label={t("all")} ref={nav}>
      <TutorialNavList list={list} current={current} section={section} />
    </nav>
  );
}

type TutorialItem = { id: string; title: string; body: string };

/**
 * Every tutorial in reading order, like a documentation site's sidebar. Each
 * title opens its sections with the arrow beside it; the open tutorial starts
 * opened, and the section being read is marked.
 */
function TutorialNavList({ list, current, section }: { list: TutorialItem[]; current?: string; section?: string }) {
  const { t } = useTranslation("tutorials");
  const [opened, setOpened] = useState<Set<string>>(() => new Set(current ? [current] : []));
  const [shown, setShown] = useState(current);
  if (current !== shown) {
    setShown(current);
    if (current && !opened.has(current)) setOpened(new Set(opened).add(current));
  }
  const toggle = (id: string) =>
    setOpened((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  return (
    <ul className="tutorial-nav-list">
      {list.map((tut) => {
        const sections = markdownHeadings(tut.body);
        const open = opened.has(tut.id);
        const here = tut.id === current;
        return (
          <li key={tut.id}>
            <div className="tutorial-nav-row">
              <Link
                to={`/tutorials/${tut.id}`}
                className="tutorial-nav-link"
                aria-current={here ? "page" : undefined}
              >
                {tut.title}
              </Link>
              {sections.length > 0 && (
                <button
                  type="button"
                  className="tutorial-nav-toggle"
                  aria-expanded={open}
                  aria-label={t(open ? "hideSections" : "showSections", { title: tut.title })}
                  onClick={() => toggle(tut.id)}
                >
                  <Icon name="chevron" size={12} className="section-chevron" />
                </button>
              )}
            </div>
            {open && sections.length > 0 && (
              <ul className="tutorial-nav-sections">
                {sections.map((sec) => (
                  <li key={sec.id}>
                    <Link
                      to={{ pathname: `/tutorials/${tut.id}`, hash: sec.id }}
                      className="tutorial-nav-link tutorial-nav-section"
                      aria-current={here && sec.id === section ? "location" : undefined}
                    >
                      {sec.title}
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </li>
        );
      })}
    </ul>
  );
}

/** The id of the section heading last scrolled past, for marking it in the sidebar. */
function useSectionInView(ids: string[], key: string | undefined, linked: string | undefined) {
  const [active, setActive] = useState<string>();
  const joined = ids.join(" ");
  useEffect(() => {
    const list = joined ? joined.split(" ") : [];
    const update = () => {
      const offset = parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--topbar-h")) || 60;
      let at: string | undefined;
      for (const id of list) {
        const el = document.getElementById(id);
        if (el && el.getBoundingClientRect().top <= offset + 48) at = id;
      }
      // At the very bottom the last short sections never reach the top: mark the
      // section a link just went to if it is in view, else the last one.
      if (list.length && window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 2) {
        const target = linked && list.includes(linked) ? document.getElementById(linked) : null;
        const top = target?.getBoundingClientRect().top;
        at = top !== undefined && top >= 0 && top < window.innerHeight ? linked : list[list.length - 1];
      }
      setActive(at);
    };
    update();
    window.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update);
    return () => {
      window.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
    };
  }, [joined, key, linked]);
  return active;
}
