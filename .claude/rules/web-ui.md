---
paths:
  - "orchestrator/web/**"
---

# Web interface

How the web app (`orchestrator/web/`) is put together, so pages stay
consistent.

## Theme

- `orchestrator/web/theme/theme.json` (colours, fonts, sizes) and `theme/mark.json` (logo) are
  the only source of the look. The Vite plugin in `scripts/theme/` generates
  `src/styles/tokens.css`, `public/favicon.svg`, the PWA icons and the
  manifest from them on every build; those are git-ignored.
- CSS uses only the `var(--…)` tokens, never raw colours. New colours or sizes
  go into `theme.json`, not the CSS.
- Font sizes use the seven `--fs-*` steps (`fs-xs` … `fs-2xl`).
- Borders of inputs, buttons and switches use `--field-border` (3:1 against
  the page).

## Layout

- The sidebar (`Sidebar.tsx`: the main menu, then the project's navigation or
  the tutorial list) is on every signed-in page at the same width. A page
  never adds a sidebar or an offset of its own.
- `.main` and the footer share one column, `--content-w` at most. The sidebar
  and that column are centred in the window as one block (`--frame-gap`), with
  the top bar's contents on the same two edges, so every page starts at the
  same left edge and the menu stays beside it on a wide screen.
- The sidebar and the side panel resize through `ResizeHandle` and
  `useStoredSize`; the page between them keeps at least `PAGE_MIN`. Dragged
  left, the sidebar slides into the empty space before it gets narrower.
- A side panel (chat, artifact) takes its room from the column's right side
  and never moves its left edge.
- Data pages use the full column; a single form uses `.page-narrow`.
- Each page has one `h1`: it names the browser tab and takes the focus after
  navigation.
- A table that can be wider than its box goes in `ScrollX`.

## Forms and dialogs

- A form's send button stays enabled and says what is missing through
  `useMissing` and `MissingNote`, which also mark the field (forms are
  `noValidate`). Disable a button only while it is busy or has nothing to do.
- Ask before a destructive action with `useConfirm`, never `window.confirm`.

## Details

- Icons come from `src/components/icons.tsx`, never text glyphs (✓ ← ▸).
- Every `<details>` gets the shared left chevron from `base.css`; don't add
  markers of your own.
- A section's explanation goes behind an `InfoTip` ("?") beside its heading
  rather than in a paragraph.
- Agent names use `.agent-name` (a colour dot; the name keeps its context's
  colour).

## Showing files

- A file is shown by `FilePreview`, in the side panel and on a shared page;
  `lib/preview.ts` decides how from its name and `media_type`. Files are
  written by agents, so nothing in one may run: no HTML from a file reaches the
  page except the highlighter's escaped output.
- When size changes what is shown, say so on the preview.

## Text and build

- Every user-facing string comes from `src/i18n/locales/en/<namespace>.json`
  through `t()`; keys are type-checked. Only English exists today.
- Format numbers, money and dates through `src/lib/format.ts`, which follows
  the active language. Clients never compute dates; the server does.
- `dist/` is build output embedded into the Go binary (`web/embed.go`). Only
  `.gitkeep` is tracked; a build deletes it, so restore it before committing.
