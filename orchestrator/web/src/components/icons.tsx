// The app's icons: one set, drawn on a 24-unit grid with round ends, so every
// icon has the same weight. Text glyphs (✓ ← ⋯ ▸) are not used as icons: they
// change with the font and sit at different sizes and heights.
//
// Icons are decorative (aria-hidden); the control or text beside them carries
// the meaning.

const PATHS = {
  menu: "M4 7h16M4 12h16M4 17h16",
  close: "M6 6l12 12M18 6 6 18",
  bell: "M6 16V11a6 6 0 1 1 12 0v5l1.6 2H4.4L6 16Zm4 4.2a2.1 2.1 0 0 0 4 0",
  repeat:
    "M17 2.5 20.5 6 17 9.5M3.5 11V9.5A3.5 3.5 0 0 1 7 6h13.5M7 21.5 3.5 18 7 14.5M20.5 13v1.5A3.5 3.5 0 0 1 17 18H3.5",
  chevron: "m9 5 7 7-7 7",
  sidebarCollapse: "M6 4.5h12A2.5 2.5 0 0 1 20.5 7v10a2.5 2.5 0 0 1-2.5 2.5H6A2.5 2.5 0 0 1 3.5 17V7A2.5 2.5 0 0 1 6 4.5ZM9.5 4.5v15m6.5-10-2.5 2.5 2.5 2.5",
  sidebarExpand: "M6 4.5h12A2.5 2.5 0 0 1 20.5 7v10a2.5 2.5 0 0 1-2.5 2.5H6A2.5 2.5 0 0 1 3.5 17V7A2.5 2.5 0 0 1 6 4.5ZM9.5 4.5v15m4-10 2.5 2.5-2.5 2.5",
  arrowLeft: "M19 12H5m6-6-6 6 6 6",
  arrowRight: "M5 12h14m-6-6 6 6-6 6",
  check: "m5 12.5 4.5 4.5L19 7",
  alert: "M12 6.5v7M12 17.5v.01",
  edit: "M4 20l1-4.2L16.3 4.5a1.8 1.8 0 0 1 2.5 0l.7.7a1.8 1.8 0 0 1 0 2.5L8.2 19 4 20ZM14 6.8l3.2 3.2",
  more: "M5.5 12h.01M12 12h.01M18.5 12h.01",
  mail: "M5.5 5h13A2.5 2.5 0 0 1 21 7.5v9a2.5 2.5 0 0 1-2.5 2.5h-13A2.5 2.5 0 0 1 3 16.5v-9A2.5 2.5 0 0 1 5.5 5ZM3.5 7.5l8.5 6 8.5-6",
  globe: "M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18ZM3 12h18M12 3c2.4 2.5 3.6 5.5 3.6 9s-1.2 6.5-3.6 9c-2.4-2.5-3.6-5.5-3.6-9s1.2-6.5 3.6-9",
  linkedin: "M6 3.5h12A2.5 2.5 0 0 1 20.5 6v12a2.5 2.5 0 0 1-2.5 2.5H6A2.5 2.5 0 0 1 3.5 18V6A2.5 2.5 0 0 1 6 3.5ZM8 10.5v6M8 7.5v.01M12 16.5v-6M12 13a2.25 2.25 0 0 1 4.5 0v3.5",
  github:
    "M9 19c-5 1.5-5-2.5-7-3m14 6v-3.87a3.37 3.37 0 0 0-.94-2.61c3.14-.35 6.44-1.54 6.44-7A5.44 5.44 0 0 0 20 4.77 5.07 5.07 0 0 0 19.91 1S18.73.65 16 2.48a13.38 13.38 0 0 0-7 0C6.27.65 5.09 1 5.09 1A5.07 5.07 0 0 0 5 4.77a5.44 5.44 0 0 0-1.5 3.78c0 5.42 3.3 6.61 6.44 7A3.37 3.37 0 0 0 9 18.13V22",
  // The main menu.
  projects: "M3.5 7A2.5 2.5 0 0 1 6 4.5h3.6l2.2 2.5H18A2.5 2.5 0 0 1 20.5 9.5V17a2.5 2.5 0 0 1-2.5 2.5H6A2.5 2.5 0 0 1 3.5 17Z",
  fleet: "M9 11.5a3.25 3.25 0 1 0 0-6.5a3.25 3.25 0 0 0 0 6.5ZM3 19.5a6 6 0 0 1 12 0M16 5.3a3.25 3.25 0 0 1 0 5.9M17.5 14.2a6 6 0 0 1 3.5 5.3",
  usage: "M4 4v16h16M8.5 16v-4M12.5 16V8M16.5 16v-6",
  schedules: "M6 5.5h12A2.5 2.5 0 0 1 20.5 8v9.5A2.5 2.5 0 0 1 18 20H6a2.5 2.5 0 0 1-2.5-2.5V8A2.5 2.5 0 0 1 6 5.5ZM3.5 10h17M8 3.5v4M16 3.5v4",
  tutorials: "M12 6.5C10 5 7 4.5 3.5 5v13c3.5-.5 6.5 0 8.5 1.5C14 18 17 17.5 20.5 18V5C17 4.5 14 5 12 6.5Zm0 0v13",
  // Files: a page (HTML, opens as a page), a document (PDF) and text (source).
  filePage: "M4 5.5h16v13H4zM4 9.5h16",
  fileDocument: "M7 3h7l4 4v14H7zM14 3v4h4",
  fileImage: "M4 5h16v14H4zM4 16.5l4.5-4.5 4 4 2.5-2.5 5 5M15.5 9v.01",
  fileFont: "M5 19 12 5l7 14M7.5 14h9",
  fileText: "M7 3h7l4 4v14H7zM14 3v4h4M10 12h5M10 16h5",
} as const;

export type IconName = keyof typeof PATHS;

// Dots are drawn as round-capped zero-length lines, which need a heavier stroke.
const HEAVY: ReadonlySet<IconName> = new Set(["more", "alert"]);

/**
 * One icon at `size` pixels (20 in toolbars, 12–14 inline with text). Small
 * icons get a slightly heavier stroke so they keep the same visual weight.
 */
export function Icon({ name, size = 20, className }: { name: IconName; size?: number; className?: string }) {
  const stroke = HEAVY.has(name) ? 3 : size <= 14 ? 2.2 : 1.7;
  return (
    <svg
      className={className ? `icon ${className}` : "icon"}
      viewBox="0 0 24 24"
      width={size}
      height={size}
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth={stroke}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={PATHS[name]} />
    </svg>
  );
}
