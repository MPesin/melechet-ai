import { useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Navigate } from "react-router-dom";
import { api } from "../api/client";
import type { Account, Share, User } from "../api/types";
import { useQuery } from "../hooks/useQuery";
import { useAction, useMissing } from "../hooks/util";
import { formatCount, formatUSD } from "../lib/format";
import { useConfirm } from "./Confirm";
import { ModelsSection } from "./Models";
import { Badge, Chip, Empty, ErrorNote, Field, InfoTip, Loading, MissingNote, RelTime } from "./ui";

/** The owner's pending invitations to a project, with the form to invite. */
export function InvitesList({ projectId }: { projectId: string }) {
  const { t } = useTranslation(["projects", "common"]);
  const q = useQuery(() => api.listInvites(projectId), [projectId]);
  const act = useAction();
  const [email, setEmail] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const need = useMissing(email.trim() === "" ? t("members.emailMissing") : undefined);
  const invites = q.data ?? [];

  const invite = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(input.current)) return;
    const address = email.trim();
    const next = await act.run(() => api.createInvite(projectId, address));
    if (next) {
      setEmail("");
      q.setData(next);
    }
  };
  const withdraw = async (id: string) => {
    const ok = await act.run(async () => {
      await api.deleteInvite(projectId, id);
      return true;
    });
    if (ok) q.setData((prev) => prev?.filter((i) => i.id !== id));
  };

  return (
    <>
      <ul className="rows">
        {invites.map((i) => (
          <li key={i.id} className="row memory-row">
            <div className="memory-main">
              <div>{i.email}</div>
              <div className="muted small">
                <Chip>{t("members.invited")}</Chip> <RelTime ts={i.created_at} />
              </div>
            </div>
            <button type="button" className="btn btn-small btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void withdraw(i.id)}>
              {t("members.withdraw")}
            </button>
          </li>
        ))}
      </ul>
      <form className="inline-form" noValidate onSubmit={(e) => void invite(e)}>
        <input
          ref={input}
          type="email"
          placeholder={t("members.placeholder")}
          aria-label={t("members.emailLabel")}
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
        />
        <button type="submit" className="btn" disabled={act.busy}>
          {t("members.invite")}
        </button>
      </form>
      <MissingNote note={need.note} id={need.id} />
      {(act.error || q.error) && <ErrorNote message={act.error ?? q.error ?? ""} />}
    </>
  );
}

/** Invitations for the reader, shown where their projects are listed. */
export function MyInvitations({ onJoined }: { onJoined: () => void }) {
  const { t } = useTranslation("projects");
  const q = useQuery(() => api.listMyInvitations(), []);
  const act = useAction();
  const invitations = q.data ?? [];
  if (invitations.length === 0) return null;

  const answer = async (id: string, accept: boolean) => {
    const ok = await act.run(async () => {
      if (accept) await api.acceptInvitation(id);
      else await api.declineInvitation(id);
      return true;
    });
    if (!ok) return;
    q.setData((prev) => prev?.filter((i) => i.id !== id));
    if (accept) onJoined();
  };

  return (
    <section className="section">
      <h2>{t("invitations.title")}</h2>
      <ul className="rows">
        {invitations.map((i) => (
          <li key={i.id} className="row memory-row">
            <div className="memory-main">
              <div>{i.project_name}</div>
              <div className="muted small">{t("invitations.from", { name: i.invited_by })}</div>
            </div>
            <button type="button" className="btn btn-small btn-primary" disabled={act.busy} onClick={() => void answer(i.id, true)}>
              {t("invitations.accept")}
            </button>
            <button type="button" className="btn btn-small btn-ghost" disabled={act.busy} onClick={() => void answer(i.id, false)}>
              {t("invitations.decline")}
            </button>
          </li>
        ))}
      </ul>
      {act.error && <ErrorNote message={act.error} />}
    </section>
  );
}

/** The Settings section where a person deletes their own account. */
export function DeleteAccountSection({ user }: { user: User }) {
  const { t } = useTranslation(["settings", "common"]);
  const act = useAction();
  const confirm = useConfirm();
  const [email, setEmail] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const own = user.email ?? "";
  const matches = own !== "" && email.trim().toLowerCase() === own.toLowerCase();
  const need = useMissing(
    matches ? undefined : email.trim() === "" ? t("deleteAccount.missing") : t("deleteAccount.mismatch", { email: own }),
  );
  if (user.is_admin || !user.email) return null;

  const remove = async (e: FormEvent) => {
    e.preventDefault();
    // Nothing is deleted without the typed address and then the confirmation.
    if (act.busy || !need.check(input.current) || !matches) return;
    const typed = email.trim();
    if (!(await confirm({
      title: t("deleteAccount.confirm.title"),
      body: t("deleteAccount.confirm.body"),
      action: t("deleteAccount.confirm.action"),
      cancel: t("deleteAccount.confirm.cancel"),
      danger: true,
    }))) return;
    const ok = await act.run(async () => {
      await api.deleteMe(typed);
      return true;
    });
    if (ok) window.location.assign("/");
  };

  return (
    <form className="card form settings-form" noValidate onSubmit={(e) => void remove(e)}>
      <h2>{t("deleteAccount.title")}</h2>
      <p className="muted section-hint">{t("deleteAccount.intro")}</p>
      <Field label={t("deleteAccount.label")} hint={t("deleteAccount.hint", { email: user.email })}>
        <input ref={input} type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="off" autoCapitalize="off" spellCheck={false} />
      </Field>
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-danger-text" disabled={act.busy}>
          {t("deleteAccount.button")}
        </button>
        <MissingNote note={need.note} id={need.id} />
      </div>
    </form>
  );
}

/** The platform admin's page: who has an account, what is shared, and whether sign-up is open. */
export function AdminPage({ user }: { user: User }) {
  // Nothing is asked of the server for someone who is not the admin.
  return user.is_admin ? <AdminTools /> : <Navigate to="/" replace />;
}

function AdminTools() {
  const { t } = useTranslation(["admin", "common"]);
  const accounts = useQuery(() => api.listAccounts(), []);
  const shares = useQuery(() => api.listAllShares(), []);
  const settings = useQuery(() => api.getPlatformSettings(), []);
  const models = useQuery(() => api.getModels(), []);
  const agents = useQuery(() => api.listAgents(), []);
  const act = useAction();
  const confirm = useConfirm();

  const setSignup = async (open: boolean) => {
    if (open && !(await confirm({
      title: t("signup.confirmOpen.title"),
      body: t("signup.confirmOpen.body"),
      action: t("signup.confirmOpen.action"),
      cancel: t("signup.confirmOpen.cancel"),
      danger: true,
    }))) return;
    const next = await act.run(() => api.updatePlatformSettings({ signup_open: open }));
    if (next) settings.setData(next);
  };
  const suspend = async (a: Account, on: boolean) => {
    if (on && !(await confirm({
      title: t("accounts.confirmSuspend.title", { name: a.name || a.email }),
      body: t("accounts.confirmSuspend.body"),
      action: t("accounts.confirmSuspend.action"),
      danger: true,
    }))) return;
    const ok = await act.run(async () => {
      if (on) await api.suspendAccount(a.id);
      else await api.restoreAccount(a.id);
      return true;
    });
    if (ok) void accounts.refetch();
  };
  const stop = async (s: Share) => {
    if (!(await confirm({
      title: t("shares.confirmStop.title", { name: s.name }),
      body: t("shares.confirmStop.body"),
      action: t("shares.confirmStop.action"),
      cancel: t("shares.confirmStop.cancel"),
      danger: true,
    }))) return;
    const ok = await act.run(async () => {
      await api.deleteShare(s.id);
      return true;
    });
    if (ok) shares.setData((prev) => prev?.filter((x) => x.id !== s.id));
  };

  return (
    <div className="page">
      <div className="page-head">
        <h1>{t("title")}</h1>
      </div>
      {act.error && <ErrorNote message={act.error} />}

      <section className="section">
        <h2>{t("signup.title")}</h2>
        <p className="muted section-hint">{t("signup.hint")}</p>
        {settings.data && (
          <p>
            <Badge tone={settings.data.signup_open ? "warning" : "neutral"} label={settings.data.signup_open ? t("signup.open") : t("signup.closed")} />{" "}
            <button type="button" className="btn btn-small" disabled={act.busy} onClick={() => void setSignup(!settings.data?.signup_open)}>
              {settings.data.signup_open ? t("signup.close") : t("signup.openIt")}
            </button>
          </p>
        )}
        {settings.data?.signup_open && !settings.data.email_ready && (
          <p className="inline-warning">{settings.data.google_ready ? t("signup.googleOnly") : t("signup.nobody")}</p>
        )}
      </section>

      {settings.data && <SignInMethodsStatus emailReady={!!settings.data.email_ready} googleReady={!!settings.data.google_ready} />}

      {models.error && <ErrorNote message={models.error} onRetry={() => void models.refetch()} />}
      {models.data && <ModelsSection catalog={models.data} agents={agents.data ?? []} onChanged={models.setData} />}

      <section className="section">
        <h2>{t("accounts.title")}</h2>
        <p className="muted section-hint">{t("accounts.hint")}</p>
        {accounts.loading && <Loading />}
        {accounts.error && <ErrorNote message={accounts.error} onRetry={() => void accounts.refetch()} />}
        <ul className="rows">
          {(accounts.data ?? []).map((a) => (
            <li key={a.id} className="row memory-row">
              <div className="memory-main">
                <div>
                  {a.name || a.email} {a.is_admin && <Chip>{t("accounts.admin")}</Chip>}{" "}
                  {a.status === "suspended" && <Badge tone="danger" label={t("accounts.suspended")} />}
                </div>
                <div className="muted small">
                  {a.email} ·{" "}
                  {t("accounts.figures", {
                    projects: formatCount(a.projects),
                    runs: formatCount(a.live_runs),
                    hours: a.worker_hours_month.toFixed(1),
                    paid: formatUSD(a.paid_month_usd),
                    shares: formatCount(a.live_shares),
                  })}
                </div>
              </div>
              {!a.is_admin && (
                <button type="button" className="btn btn-small" disabled={act.busy} onClick={() => void suspend(a, a.status === "active")}>
                  {a.status === "active" ? t("accounts.suspend") : t("accounts.restore")}
                </button>
              )}
            </li>
          ))}
        </ul>
      </section>

      <section className="section">
        <h2>{t("shares.title")}</h2>
        <p className="muted section-hint">{t("shares.hint")}</p>
        {shares.loading && <Loading />}
        {shares.error && <ErrorNote message={shares.error} onRetry={() => void shares.refetch()} />}
        {shares.data && shares.data.length === 0 && <Empty title={t("shares.emptyTitle")} />}
        <ul className="rows">
          {(shares.data ?? []).map((s) => (
            <li key={s.id} className="row memory-row">
              <div className="memory-main">
                <div className="mono">{s.name}</div>
                <div className="muted small">
                  <Chip>{s.mode === "link" ? t("shares.link") : t("shares.person")}</Chip>{" "}
                  {t("shares.by", { name: s.shared_by, project: s.project_name })} <RelTime ts={s.created_at} />
                </div>
              </div>
              <button type="button" className="btn btn-small btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void stop(s)}>
                {t("shares.stop")}
              </button>
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}

/** Whether email and Google are set up, and a test email to check the email settings. */
function SignInMethodsStatus({ emailReady, googleReady }: { emailReady: boolean; googleReady: boolean }) {
  const { t } = useTranslation("admin");
  const act = useAction();
  const [sent, setSent] = useState(false);
  const test = async () => {
    setSent(false);
    const ok = await act.run(async () => {
      await api.sendTestEmail();
      return true;
    });
    if (ok) setSent(true);
  };
  const status = (ready: boolean) => <Badge tone={ready ? "success" : "neutral"} label={ready ? t("methods.ready") : t("methods.notReady")} />;
  return (
    <section className="section">
      <h2>
        {t("methods.title")}
        <InfoTip topic={t("methods.title")}>{t("methods.hint")}</InfoTip>
      </h2>
      <ul className="rows">
        <li className="row memory-row">
          <div className="memory-main">{t("methods.email")}</div>
          <div className="row-end">
            {emailReady && (
              <button type="button" className="btn btn-small" disabled={act.busy} onClick={() => void test()}>
                {act.busy ? t("methods.testing") : t("methods.test")}
              </button>
            )}
            {status(emailReady)}
          </div>
        </li>
        <li className="row memory-row">
          <div className="memory-main">{t("methods.google")}</div>
          {status(googleReady)}
        </li>
      </ul>
      {sent && <p className="muted small" role="status">{t("methods.testSent")}</p>}
      {act.error && <ErrorNote message={act.error} />}
    </section>
  );
}
