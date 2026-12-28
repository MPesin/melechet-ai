import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { useTranslation } from "react-i18next";

/** What a confirmation asks: the title is the question, the buttons are verbs. */
export type Question = {
  title: string;
  /** What happens if the person goes on. */
  body?: string;
  /** The button that goes on, e.g. "Delete schedule". */
  action: string;
  /** The button that changes nothing; "Cancel" when left out. */
  cancel?: string;
  /** The action destroys or stops something: a red button, and the focus starts on the other one. */
  danger?: boolean;
};

type Pending = { id: number; question: Question; owner: object; opener: HTMLElement | null; resolve: (ok: boolean) => void };

const ConfirmContext = createContext<{
  ask: (question: Question, owner: object) => Promise<boolean>;
  drop: (owner: object) => void;
} | null>(null);

/** A press this soon after the dialog opened is the second half of a double click, not an answer. */
const SETTLE_MS = 300;

/**
 * The app's one confirmation dialog, on the native <dialog>: showModal keeps
 * the focus inside, makes the page behind inert and closes on Escape.
 */
export function ConfirmProvider({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const titleId = useId();
  const bodyId = useId();
  // The ref answers "is one open?" at once, before React has rendered it.
  const pending = useRef<Pending | null>(null);
  const [shown, setShown] = useState<Pending | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const actionButton = useRef<HTMLButtonElement>(null);
  const cancelButton = useRef<HTMLButtonElement>(null);
  const openedAt = useRef(0);
  const count = useRef(0);

  const settle = useCallback((ok: boolean) => {
    const p = pending.current;
    if (!p) return;
    pending.current = null;
    if (dialog.current?.open) dialog.current.close();
    setShown(null);
    if (p.opener?.isConnected) p.opener.focus();
    p.resolve(ok);
  }, []);

  const ask = useCallback((question: Question, owner: object) => {
    // One question at a time: a second request while one is open is refused.
    if (pending.current) return Promise.resolve(false);
    return new Promise<boolean>((resolve) => {
      const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      pending.current = { id: ++count.current, question, owner, opener, resolve };
      setShown(pending.current);
    });
  }, []);

  const drop = useCallback(
    (owner: object) => {
      if (pending.current?.owner === owner) settle(false);
    },
    [settle],
  );

  useLayoutEffect(() => {
    const d = dialog.current;
    if (!shown || !d || d.open) return;
    d.showModal();
    openedAt.current = performance.now();
    (shown.question.danger ? cancelButton : actionButton).current?.focus();
  }, [shown]);

  const onKeyDown = (e: KeyboardEvent) => {
    // A key still held down from opening the dialog must not answer it.
    if (e.repeat && (e.key === "Enter" || e.key === " ")) e.preventDefault();
    // Escape closes this dialog only, not also a panel or menu behind it.
    if (e.key === "Escape") e.stopPropagation();
  };

  const value = useMemo(() => ({ ask, drop }), [ask, drop]);
  const q = shown?.question;
  return (
    <ConfirmContext.Provider value={value}>
      {children}
      {q && (
        <dialog
          // A dialog of its own for each question: nothing left of the one before can answer this one.
          key={shown.id}
          ref={dialog}
          className="confirm"
          aria-labelledby={titleId}
          aria-describedby={q.body ? bodyId : undefined}
          onClose={(e) => {
            if (e.currentTarget === dialog.current) settle(false);
          }}
          onKeyDown={onKeyDown}
        >
          <div className="confirm-box">
            <h2 id={titleId}>{q.title}</h2>
            {q.body && <p id={bodyId}>{q.body}</p>}
            <div className="form-actions confirm-actions">
              <button
                type="button"
                ref={actionButton}
                className={`btn ${q.danger ? "btn-danger" : "btn-primary"}`}
                onClick={() => {
                  if (performance.now() - openedAt.current >= SETTLE_MS) settle(true);
                }}
              >
                {q.action}
              </button>
              <button type="button" ref={cancelButton} className="btn" onClick={() => settle(false)}>
                {q.cancel ?? t("actions.cancel")}
              </button>
            </div>
          </div>
        </dialog>
      )}
    </ConfirmContext.Provider>
  );
}

/**
 * Ask before an action that is hard to undo:
 * `if (!(await confirm({ title, body, action, danger: true }))) return;`
 * Resolves to true only when the person presses the action button. Escape,
 * the other button, a second request while one is open and the asking
 * component going away all resolve to false.
 */
export function useConfirm(): (question: Question) => Promise<boolean> {
  const ctx = useContext(ConfirmContext);
  if (!ctx) throw new Error("useConfirm outside ConfirmProvider");
  const owner = useRef({}).current;
  useEffect(() => () => ctx.drop(owner), [ctx, owner]);
  return useCallback((question: Question) => ctx.ask(question, owner), [ctx, owner]);
}
