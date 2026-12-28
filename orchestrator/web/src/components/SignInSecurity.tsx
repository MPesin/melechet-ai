import { useEffect, useRef, useState, type FormEvent } from "react";
import { useSearchParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import type { SignInMethods, TwoFactorSetup } from "../api/types";
import { useQuery } from "../hooks/useQuery";
import { useAction, useMissing } from "../hooks/util";
import { usePasswordProblem } from "../lib/password";
import { NewPasswordField } from "./NewPasswordField";
import { CodeInput } from "./CodeInput";
import { GoogleMark } from "./GoogleMark";
import { useConfirm } from "./Confirm";
import { Badge, ErrorNote, Field, InfoTip, Loading, MissingNote } from "./ui";


/** The Settings section for how a person signs in: password, two-factor, Google. */
export function SignInSection() {
  const { t } = useTranslation("settings");
  const q = useQuery(() => api.getSignIn(), []);
  const m = q.data;
  const patch = (next: Partial<SignInMethods>) => q.setData((prev) => (prev ? { ...prev, ...next } : prev));

  return (
    <section className="card form settings-form">
      <h2>
        {t("security.title")}
        <InfoTip topic={t("security.title")}>{t("security.tip")}</InfoTip>
      </h2>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {m && (
        <>
          <p>{t("security.email", { email: m.email })}</p>
          <GooglePart methods={m} onChange={() => void q.refetch()} />
          <PasswordPart hasPassword={m.has_password} onSaved={() => patch({ has_password: true })} />
          <TwoFactorPart methods={m} onChange={() => void q.refetch()} />
        </>
      )}
    </section>
  );
}

function PasswordPart({ hasPassword, onSaved }: { hasPassword: boolean; onSaved: () => void }) {
  const { t } = useTranslation("settings");
  const act = useAction();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [done, setDone] = useState(false);
  const currentRef = useRef<HTMLInputElement>(null);
  const nextRef = useRef<HTMLInputElement>(null);
  const missingCurrent = hasPassword && !current;
  const nextProblem = usePasswordProblem(next);
  const need = useMissing(missingCurrent ? t("security.password.missingCurrent") : nextProblem);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setDone(false);
    if (act.busy || !need.check(missingCurrent ? currentRef.current : nextRef.current)) return;
    const ok = await act.run(async () => {
      await api.setPassword(next, hasPassword ? current : undefined);
      return true;
    });
    if (ok) {
      setCurrent("");
      setNext("");
      setDone(true);
      onSaved();
    }
  };

  return (
    <form className="form" noValidate onSubmit={(e) => void save(e)}>
      <h3>{hasPassword ? t("security.password.title") : t("security.password.titleNone")}</h3>
      {!hasPassword && <p className="muted small">{t("security.password.none")}</p>}
      {hasPassword && (
        <Field label={t("security.password.current")}>
          <input
            ref={currentRef}
            type="password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
            autoComplete="current-password"
          />
        </Field>
      )}
      <NewPasswordField
        label={t("security.password.new")}
        value={next}
        onChange={setNext}
        inputRef={nextRef}
        id="settings-password-rules"
      />
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn" disabled={act.busy}>
          {act.busy
            ? t("security.password.saving")
            : hasPassword
              ? t("security.password.change")
              : t("security.password.set")}
        </button>
        <MissingNote note={need.note} id={need.id} />
        {done && <span className="muted" role="status">{t("security.password.done")}</span>}
      </div>
    </form>
  );
}

function TwoFactorPart({ methods, onChange }: { methods: SignInMethods; onChange: () => void }) {
  const { t } = useTranslation("settings");
  const act = useAction();
  const [setup, setSetup] = useState<TwoFactorSetup>();
  const [codes, setCodes] = useState<string[]>();

  const start = async () => {
    const s = await act.run(() => api.startTwoFactor());
    if (s) setSetup(s);
  };

  if (codes) {
    return (
      <RecoveryCodes
        codes={codes}
        onSaved={() => {
          setCodes(undefined);
          onChange();
        }}
      />
    );
  }

  return (
    <div className="form">
      <h3 className="security-row">
        {t("security.twoFactor.title")}
        <Badge tone={methods.two_factor ? "success" : "neutral"} label={methods.two_factor ? t("security.twoFactor.on") : t("security.twoFactor.off")} />
      </h3>
      {methods.two_factor ? (
        <ManageTwoFactor methods={methods} onCodes={setCodes} onOff={onChange} />
      ) : setup ? (
        <ConfirmTwoFactor
          setup={setup}
          onCancel={() => setSetup(undefined)}
          onOn={(c) => {
            setSetup(undefined);
            setCodes(c);
          }}
        />
      ) : (
        <>
          <p className="muted small">{t("security.twoFactor.offIntro")}</p>
          {act.error && <ErrorNote message={act.error} />}
          <div className="form-actions">
            <button type="button" className="btn" disabled={act.busy} onClick={() => void start()}>
              {act.busy ? t("security.twoFactor.starting") : t("security.twoFactor.setUp")}
            </button>
          </div>
        </>
      )}
    </div>
  );
}

/** A code input with its missing-note, shared by the two-factor forms. */
function useCodeField() {
  const { t } = useTranslation("settings");
  const [code, setCode] = useState("");
  const ref = useRef<HTMLInputElement>(null);
  const need = useMissing(!code.trim() ? t("security.twoFactor.missingCode") : undefined);
  const input = <CodeInput kind="either" value={code} onChange={setCode} inputRef={ref} />;
  return {
    code: code.replace(/\s/g, ""),
    input,
    note: need.note,
    noteId: need.id,
    ready: () => need.check(ref.current),
    clear: () => setCode(""),
  };
}

function ConfirmTwoFactor({
  setup,
  onCancel,
  onOn,
}: {
  setup: TwoFactorSetup;
  onCancel: () => void;
  onOn: (codes: string[]) => void;
}) {
  const { t } = useTranslation(["settings", "common"]);
  const act = useAction();
  const field = useCodeField();

  const confirm = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !field.ready()) return;
    const r = await act.run(() => api.enableTwoFactor(field.code));
    if (r) onOn(r.codes);
    else field.clear();
  };

  return (
    <form className="form" noValidate onSubmit={(e) => void confirm(e)}>
      <p className="small">{t("security.twoFactor.scan")}</p>
      <img className="qr-code" src={setup.qr_code} alt="" width="180" height="180" />
      <p className="small">
        {t("security.twoFactor.secret")}: <span className="mono">{setup.secret}</span>
      </p>
      <Field label={t("security.twoFactor.code")}>{field.input}</Field>
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary" disabled={act.busy}>
          {act.busy ? t("security.twoFactor.turningOn") : t("security.twoFactor.turnOn")}
        </button>
        <button type="button" className="btn btn-ghost" disabled={act.busy} onClick={onCancel}>
          {t("common:actions.cancel")}
        </button>
        <MissingNote note={field.note} id={field.noteId} />
      </div>
    </form>
  );
}

function ManageTwoFactor({
  methods,
  onCodes,
  onOff,
}: {
  methods: SignInMethods;
  onCodes: (codes: string[]) => void;
  onOff: () => void;
}) {
  const { t } = useTranslation("settings");
  const act = useAction();
  const confirm = useConfirm();
  const field = useCodeField();

  const renew = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !field.ready()) return;
    const r = await act.run(() => api.newRecoveryCodes(field.code));
    field.clear();
    if (r) onCodes(r.codes);
  };
  const turnOff = async () => {
    if (act.busy || !field.ready()) return;
    if (!(await confirm({
      title: t("security.twoFactor.confirmOff.title"),
      body: t("security.twoFactor.confirmOff.body"),
      action: t("security.twoFactor.confirmOff.action"),
      cancel: t("security.twoFactor.confirmOff.cancel"),
      danger: true,
    }))) return;
    const ok = await act.run(async () => {
      await api.disableTwoFactor(field.code);
      return true;
    });
    field.clear();
    if (ok) onOff();
  };

  return (
    <form className="form" noValidate onSubmit={(e) => void renew(e)}>
      <p className="small">{t("security.twoFactor.codesLeft", { count: methods.recovery_codes_left })}</p>
      {methods.recovery_codes_left <= 3 && <p className="inline-warning">{t("security.twoFactor.codesLow")}</p>}
      <p className="muted small">{t("security.twoFactor.manageIntro")}</p>
      <Field label={t("security.twoFactor.code")}>{field.input}</Field>
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn" disabled={act.busy}>
          {t("security.twoFactor.newCodes")}
        </button>
        <button type="button" className="btn btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void turnOff()}>
          {t("security.twoFactor.turnOff")}
        </button>
        <MissingNote note={field.note} id={field.noteId} />
      </div>
    </form>
  );
}

/** The recovery codes, shown once right after they are made. */
function RecoveryCodes({ codes, onSaved }: { codes: string[]; onSaved: () => void }) {
  const { t } = useTranslation("settings");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(codes.join("\n"));
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="form">
      <h3>{t("security.twoFactor.codesTitle")}</h3>
      <p className="small">{t("security.twoFactor.codesIntro")}</p>
      <ul className="recovery-codes">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <div className="form-actions">
        <button type="button" className="btn" onClick={() => void copy()}>
          {copied ? t("security.twoFactor.copied") : t("security.twoFactor.copy")}
        </button>
        <button type="button" className="btn btn-primary" onClick={onSaved}>
          {t("security.twoFactor.saved")}
        </button>
      </div>
    </div>
  );
}

const GOOGLE_RESULTS = ["connected", "taken", "failed"] as const;
type GoogleResult = (typeof GOOGLE_RESULTS)[number];

/**
 * A Google account as another way to sign in. Any Google account may be
 * connected, after the password proves this account is the person's own, as
 * Google advises before linking. Disconnecting needs a password, so the
 * person keeps a way in.
 */
function GooglePart({ methods: m, onChange }: { methods: SignInMethods; onChange: () => void }) {
  const { t } = useTranslation(["settings", "common"]);
  const [search, setSearch] = useSearchParams();
  const [result, setResult] = useState<GoogleResult>();
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState("");
  const ref = useRef<HTMLInputElement>(null);
  const act = useAction();
  const need = useMissing(!password ? t("security.google.missingPassword") : undefined);

  // What Google sent the person back with (?google=...), shown once.
  useEffect(() => {
    const r = search.get("google");
    if (!r) return;
    setResult((GOOGLE_RESULTS as readonly string[]).includes(r) ? (r as GoogleResult) : "failed");
    const next = new URLSearchParams(search);
    next.delete("google");
    setSearch(next, { replace: true });
  }, [search, setSearch]);

  if (!m.google && !m.google_available) return null;

  const close = () => {
    setOpen(false);
    setPassword("");
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(ref.current)) return;
    if (m.google) {
      const ok = await act.run(async () => {
        await api.disconnectGoogle(password);
        return true;
      });
      if (ok) {
        close();
        setResult(undefined);
        onChange();
      }
      return;
    }
    const r = await act.run(() => api.connectGoogle(password));
    if (r) window.location.assign(r.url);
  };

  return (
    <div className="form">
      <h3 className="security-row">
        <GoogleMark size={16} />
        {t("security.google.title")}
        <Badge tone={m.google ? "success" : "neutral"} label={m.google ? t("security.google.on") : t("security.google.off")} />
      </h3>
      {result && (
        <p className={result === "connected" ? "muted" : "inline-danger"} role="status">
          {t(`security.google.result.${result}`)}
        </p>
      )}
      <p className="muted">
        {m.google
          ? m.google_email
            ? t("security.google.connectedAs", { email: m.google_email })
            : t("security.google.connectedNoAddress")
          : t("security.google.intro")}
      </p>
      {!m.has_password && <p className="muted small">{t("security.google.needPassword")}</p>}
      {!open && m.has_password && (
        <div className="form-actions">
          <button type="button" className="btn" onClick={() => setOpen(true)}>
            {m.google ? t("security.google.disconnect") : t("security.google.connect")}
          </button>
        </div>
      )}
      {open && m.has_password && (
        <form className="form" noValidate onSubmit={(e) => void submit(e)}>
          <Field label={t("security.google.password")} hint={m.google ? t("security.google.disconnectHint") : t("security.google.connectHint")}>
            <input ref={ref} type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" />
          </Field>
          {act.error && <ErrorNote message={act.error} />}
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={act.busy}>
              {act.busy ? t("security.google.busy") : m.google ? t("security.google.disconnectConfirm") : t("security.google.continue")}
            </button>
            <button type="button" className="btn btn-ghost" onClick={close}>
              {t("common:actions.cancel")}
            </button>
            <MissingNote note={need.note} id={need.id} />
          </div>
        </form>
      )}
    </div>
  );
}
