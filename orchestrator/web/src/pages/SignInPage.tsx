import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { ApiError, auth, googleUrl } from "../api/client";
import type { AuthOptions, EmailLinkInfo, SignedIn } from "../api/types";
import { Footer } from "../components/Footer";
import { ErrorNote, Field, Loading, MissingNote } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useAction, useMissing } from "../hooks/util";
import { GoogleButton } from "../components/GoogleMark";
import { usePasswordProblem } from "../lib/password";
import { NewPasswordField } from "../components/NewPasswordField";
import { CodeInput } from "../components/CodeInput";

const SIGNIN_ERRORS = ["closed", "unverified", "connect", "suspended", "failed"] as const;

/** The card every signed-out page sits in: the mark, the name, then the content. */
function AuthShell({ children }: { children: ReactNode }) {
  const { t } = useTranslation("common");
  return (
    <div className="splash splash-with-footer">
      <main className="card auth-card">
        <header className="auth-brand">
          <img src="/favicon.svg" alt="" width="56" height="56" />
          <h1>{t("app.name")}</h1>
          <p className="auth-tagline muted">
            <span lang="he">{t("app.taglineHebrew")}</span> · {t("app.tagline")}
          </p>
        </header>
        {children}
      </main>
      <Footer />
    </div>
  );
}

/** Reads (and removes) what the Google callback put in the address: a code step or an error. */
function takeRedirectState(): { twoFactor: boolean; error?: (typeof SIGNIN_ERRORS)[number] } {
  const params = new URLSearchParams(window.location.search);
  const step = params.get("signin");
  const err = params.get("signin_error");
  if (!step && !err) return { twoFactor: false };
  params.delete("signin");
  params.delete("signin_error");
  const rest = params.toString();
  window.history.replaceState(null, "", window.location.pathname + (rest ? `?${rest}` : "") + window.location.hash);
  const known = SIGNIN_ERRORS.find((e) => e === err);
  return { twoFactor: step === "two-factor", error: err ? (known ?? "failed") : undefined };
}

type View = "signIn" | "signUp" | "forgot" | "twoFactor" | "sentSignUp" | "sentReset";

/** The first page: sign in, create an account, reset a password, and the two-factor step. */
export function SignInPage({ onSignedIn }: { onSignedIn: () => void }) {
  const { t } = useTranslation("auth");
  const [redirect] = useState(takeRedirectState);
  const [view, setView] = useState<View>(redirect.twoFactor ? "twoFactor" : "signIn");
  const [notice, setNotice] = useState<string | undefined>(redirect.error ? t(`errors.${redirect.error}`) : undefined);
  const [email, setEmail] = useState("");
  const options = useQuery(() => auth.options(), []);

  const go = (next: View) => {
    setNotice(undefined);
    setView(next);
  };
  const after = (r: SignedIn) => (r.status === "two_factor" ? go("twoFactor") : onSignedIn());

  if (options.loading && !options.data) {
    return (
      <AuthShell>
        <Loading />
      </AuthShell>
    );
  }
  if (options.error || !options.data) {
    return (
      <AuthShell>
        <ErrorNote message={options.error ?? ""} onRetry={() => void options.refetch()} />
      </AuthShell>
    );
  }
  const o = options.data;

  if (view === "twoFactor") {
    return (
      <AuthShell>
        <TwoFactorStep
          onSignedIn={onSignedIn}
          onRestart={(why) => {
            setView("signIn");
            setNotice(why);
          }}
        />
      </AuthShell>
    );
  }
  if (view === "sentSignUp" || view === "sentReset") {
    return (
      <AuthShell>
        <section className="auth-body" aria-live="polite">
          <h2>{t("sent.title")}</h2>
          <p>{t(view === "sentSignUp" ? "sent.signUp" : "sent.reset", { email })}</p>
          <button type="button" className="btn" onClick={() => go("signIn")}>
            {t("sent.back")}
          </button>
        </section>
      </AuthShell>
    );
  }
  if (view === "forgot") {
    return (
      <AuthShell>
        <section className="auth-body">
          <h2>{t("forgot.title")}</h2>
          {o.password_reset ? (
            <>
              <p className="muted">{t("forgot.intro")}</p>
              <EmailForm
                email={email}
                setEmail={setEmail}
                button={t("forgot.button")}
                busyLabel={t("forgot.busy")}
                send={(address) => auth.forgotPassword(address)}
                onSent={() => go("sentReset")}
              />
            </>
          ) : (
            <p className="auth-note">{t("forgot.unavailable")}</p>
          )}
          <button type="button" className="link-btn" onClick={() => go("signIn")}>
            {t("sent.back")}
          </button>
        </section>
      </AuthShell>
    );
  }

  // The form first, then "or" and Google below it; with no form above, no "or".
  const google = (afterForm: boolean) =>
    o.google &&
    (view === "signIn" || o.signup_open) && (
      <>
        {afterForm && (
          <p className="auth-or" aria-hidden="true">
            <span>{t("google.or")}</span>
          </p>
        )}
        <GoogleButton href={googleUrl(window.location.pathname + window.location.search)} label={t("google.button")} />
      </>
    );

  return (
    <AuthShell>
      <section className="auth-body">
        <h2>{view === "signIn" ? t("signIn.title") : t("signUp.title")}</h2>
        {notice && <p className="inline-danger" role="alert">{notice}</p>}
        {view === "signIn" && (
          <>
            <PasswordForm email={email} setEmail={setEmail} onDone={after} onForgot={() => go("forgot")} />
            {google(true)}
          </>
        )}
        {view === "signUp" && <SignUp options={o} google={google(o.email_signup)} email={email} setEmail={setEmail} onSent={() => go("sentSignUp")} />}
      </section>
      <p className="auth-switch">
        {view === "signIn" ? (
          o.signup_open && (
            <>
              {t("signIn.newHere")}{" "}
              <button type="button" className="link-btn" onClick={() => go("signUp")}>
                {t("signIn.createAccount")}
              </button>
            </>
          )
        ) : (
          <>
            {t("signUp.haveAccount")}{" "}
            <button type="button" className="link-btn" onClick={() => go("signIn")}>
              {t("signUp.signIn")}
            </button>
          </>
        )}
      </p>
    </AuthShell>
  );
}

function SignUp({
  options,
  google,
  email,
  setEmail,
  onSent,
}: {
  options: AuthOptions;
  google: ReactNode;
  email: string;
  setEmail: (v: string) => void;
  onSent: () => void;
}) {
  const { t } = useTranslation("auth");
  if (!options.signup_open) return <p className="auth-note">{t("signUp.closed")}</p>;
  return (
    <>
      {options.email_signup ? (
        <>
          <p className="muted">{t("signUp.intro")}</p>
          <EmailForm
            email={email}
            setEmail={setEmail}
            button={t("signUp.button")}
            busyLabel={t("signUp.busy")}
            send={(address) => auth.signUp(address)}
            onSent={onSent}
          />
        </>
      ) : (
        <p className="auth-note">
          {t("signUp.emailUnavailable")} {options.google && t("signUp.googleInstead")}
        </p>
      )}
      {google}
    </>
  );
}

function PasswordForm({
  email,
  setEmail,
  onDone,
  onForgot,
}: {
  email: string;
  setEmail: (v: string) => void;
  onDone: (r: SignedIn) => void;
  onForgot: () => void;
}) {
  const { t } = useTranslation("auth");
  const act = useAction();
  const [password, setPassword] = useState("");
  const emailRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);
  const need = useMissing(!email.trim() ? t("missing.email") : !password ? t("missing.password") : undefined);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(!email.trim() ? emailRef.current : passwordRef.current)) return;
    const r = await act.run(() => auth.signIn(email.trim(), password));
    if (r) onDone(r);
    else setPassword("");
  };

  return (
    <form className="form" noValidate onSubmit={(e) => void submit(e)}>
      <Field label={t("fields.email")}>
        <input
          ref={emailRef}
          type="email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          autoComplete="email"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
        />
      </Field>
      <MissingNote field note={!email.trim() ? need.note : undefined} id={need.id} />
      <div className="field">
        <div className="field-label-row">
          <label className="field-label" htmlFor="signin-password">
            {t("fields.password")}
          </label>
          <button type="button" className="link-btn" onClick={onForgot}>
            {t("signIn.forgot")}
          </button>
        </div>
        <input
          id="signin-password"
          ref={passwordRef}
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="current-password"
        />
      </div>
      <MissingNote field note={email.trim() ? need.note : undefined} id={need.id} />
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary btn-large auth-wide" disabled={act.busy}>
          {act.busy ? t("signIn.busy") : t("signIn.button")}
        </button>
      </div>
    </form>
  );
}

/** An email address and a send button; the answer is the same whether or not the address has an account. */
function EmailForm({
  email,
  setEmail,
  button,
  busyLabel,
  send,
  onSent,
}: {
  email: string;
  setEmail: (v: string) => void;
  button: string;
  busyLabel: string;
  send: (email: string) => Promise<unknown>;
  onSent: () => void;
}) {
  const { t } = useTranslation("auth");
  const act = useAction();
  const ref = useRef<HTMLInputElement>(null);
  const need = useMissing(!email.trim() ? t("missing.email") : undefined);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(ref.current)) return;
    const ok = await act.run(async () => {
      await send(email.trim());
      return true;
    });
    if (ok) onSent();
  };
  return (
    <form className="form" noValidate onSubmit={(e) => void submit(e)}>
      <Field label={t("fields.email")}>
        <input
          ref={ref}
          type="email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          autoComplete="email"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
        />
      </Field>
      <MissingNote field note={need.note} id={need.id} />
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary btn-large auth-wide" disabled={act.busy}>
          {act.busy ? busyLabel : button}
        </button>
      </div>
    </form>
  );
}

/** Resolves to undefined, after calling `onExpired`, when the server answers 410 (the step or link is gone). */
async function unlessExpired<T>(p: Promise<T>, onExpired: () => void): Promise<T | undefined> {
  try {
    return await p;
  } catch (err) {
    if (err instanceof ApiError && err.status === 410) {
      onExpired();
      return undefined;
    }
    throw err;
  }
}

/** The code asked after the password (or Google) when the account has two-factor sign-in on. */
function TwoFactorStep({ onSignedIn, onRestart }: { onSignedIn: () => void; onRestart: (why?: string) => void }) {
  const { t } = useTranslation("auth");
  const act = useAction();
  const [recovery, setRecovery] = useState(false);
  const [code, setCode] = useState("");
  const ref = useRef<HTMLInputElement>(null);
  const need = useMissing(!code.trim() ? t("missing.code") : undefined);

  useEffect(() => ref.current?.focus(), [recovery]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(ref.current)) return;
    let expired = false;
    const r = await act.run(() =>
      unlessExpired(auth.twoFactor(code.replace(/\s/g, "")), () => {
        expired = true;
      }),
    );
    if (expired) onRestart(t("twoFactor.expired"));
    else if (r?.status === "signed_in") onSignedIn();
    else setCode("");
  };

  return (
    <section className="auth-body">
      <h2>{t("twoFactor.title")}</h2>
      <p className="muted">{recovery ? t("twoFactor.introRecovery") : t("twoFactor.intro")}</p>
      <form className="form" noValidate onSubmit={(e) => void submit(e)}>
        <Field label={recovery ? t("fields.recoveryCode") : t("fields.code")}>
          <CodeInput key={recovery ? "recovery" : "app"} kind={recovery ? "recovery" : "app"} value={code} onChange={setCode} inputRef={ref} />
        </Field>
        <MissingNote field note={need.note} id={need.id} />
        {act.error && <ErrorNote message={act.error} />}
        <div className="form-actions">
          <button type="submit" className="btn btn-primary btn-large auth-wide" disabled={act.busy}>
            {act.busy ? t("twoFactor.busy") : t("twoFactor.button")}
          </button>
        </div>
      </form>
      <div className="auth-links">
        <button
          type="button"
          className="link-btn"
          onClick={() => {
            setRecovery((v) => !v);
            setCode("");
            act.clearError();
          }}
        >
          {recovery ? t("twoFactor.useApp") : t("twoFactor.useRecovery")}
        </button>
        <button type="button" className="link-btn" onClick={() => onRestart()}>
          {t("twoFactor.cancel")}
        </button>
      </div>
    </section>
  );
}

/** The token from the address's fragment (#token=…), removed from the address bar and history. */
function takeToken(): string {
  const token = new URLSearchParams(window.location.hash.slice(1)).get("token") ?? "";
  if (window.location.hash) window.history.replaceState(null, "", window.location.pathname);
  return token;
}

/**
 * Where an email link lands: finish creating an account (name and password),
 * or choose a new password. Shown whether or not someone is signed in here.
 */
export function EmailLinkPage({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation("auth");
  const [token] = useState(takeToken);
  const [twoFactor, setTwoFactor] = useState(false);
  const link = useQuery<EmailLinkInfo | null>(async () => {
    if (!token) return null;
    try {
      return await auth.link(token);
    } catch (e) {
      if (e instanceof ApiError && (e.status === 410 || e.status === 400 || e.status === 404)) return null;
      throw e;
    }
  }, [token]);
  const toStart = onDone;

  if (twoFactor) {
    return (
      <AuthShell>
        <TwoFactorStep onSignedIn={toStart} onRestart={toStart} />
      </AuthShell>
    );
  }
  if (link.loading && link.data === undefined) {
    return (
      <AuthShell>
        <Loading />
      </AuthShell>
    );
  }
  if (link.error) {
    return (
      <AuthShell>
        <ErrorNote message={link.error} onRetry={() => void link.refetch()} />
      </AuthShell>
    );
  }
  if (!link.data) {
    return (
      <AuthShell>
        <section className="auth-body">
          <h2>{t("link.expiredTitle")}</h2>
          <p>{t("link.expired")}</p>
          <button type="button" className="btn" onClick={toStart}>
            {t("link.toStart")}
          </button>
        </section>
      </AuthShell>
    );
  }
  return (
    <AuthShell>
      <LinkForm
        link={link.data}
        token={token}
        onDone={(r) => (r.status === "two_factor" ? setTwoFactor(true) : toStart())}
        onExpired={() => link.setData(null)}
      />
    </AuthShell>
  );
}

function LinkForm({
  link,
  token,
  onDone,
  onExpired,
}: {
  link: EmailLinkInfo;
  token: string;
  onDone: (r: SignedIn) => void;
  onExpired: () => void;
}) {
  const { t } = useTranslation("auth");
  const act = useAction();
  const welcome = link.purpose === "signup";
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const nameRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);
  const missingName = welcome && !name.trim();
  const passwordProblem = usePasswordProblem(password);
  const need = useMissing(missingName ? t("missing.name") : passwordProblem);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(missingName ? nameRef.current : passwordRef.current)) return;
    let expired = false;
    const r = await act.run(() =>
      unlessExpired(welcome ? auth.completeSignUp(token, name.trim(), password) : auth.resetPassword(token, password), () => {
        expired = true;
      }),
    );
    if (expired) onExpired();
    else if (r) onDone(r);
  };

  return (
    <section className="auth-body">
      <h2>{welcome ? t("link.welcomeTitle") : t("link.resetTitle")}</h2>
      <p className="muted">{t(welcome ? "link.welcomeIntro" : "link.resetIntro", { email: link.email })}</p>
      <form className="form" noValidate onSubmit={(e) => void submit(e)}>
        {/* Lets a password manager file the new password under the right address. */}
        <input type="email" value={link.email} autoComplete="username" readOnly hidden />
        {welcome && (
          <Field label={t("fields.name")} hint={t("fields.nameHint")}>
            <input ref={nameRef} value={name} onChange={(e) => setName(e.target.value)} autoComplete="name" maxLength={200} />
          </Field>
        )}
        <MissingNote field note={missingName ? need.note : undefined} id={need.id} />
        <NewPasswordField
          label={welcome ? t("fields.choosePassword") : t("fields.newPassword")}
          value={password}
          onChange={setPassword}
          inputRef={passwordRef}
          id="new-password-rules"
        />
        <MissingNote field note={missingName ? undefined : need.note} id={need.id} />
        {act.error && <ErrorNote message={act.error} />}
        <div className="form-actions">
          <button type="submit" className="btn btn-primary btn-large auth-wide" disabled={act.busy}>
            {welcome
              ? act.busy
                ? t("link.welcomeBusy")
                : t("link.welcomeButton")
              : act.busy
                ? t("link.resetBusy")
                : t("link.resetButton")}
          </button>
        </div>
      </form>
    </section>
  );
}
