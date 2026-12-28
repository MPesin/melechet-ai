import { useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api, API_BASE } from "../api/client";
import { useQuery } from "../hooks/useQuery";
import { useAction } from "../hooks/util";
import { useConfirm } from "./Confirm";
import { ErrorNote, Loading, RelTime } from "./ui";

/** How to take a project's code out and bring one's own in: a zip, or git with an access token. */
export function CodeSection({ projectId }: { projectId: string }) {
  const { t } = useTranslation(["projects", "common"]);
  const q = useQuery(() => api.getProjectCode(projectId), [projectId]);
  const act = useAction();
  const confirm = useConfirm();
  // Shown once, when it is made: only its hash is stored.
  const [token, setToken] = useState<string>();
  const code = q.data;

  const make = async () => {
    if (code?.token_created_at && !(await confirm({
      title: t("code.confirmNew.title"),
      body: t("code.confirmNew.body"),
      action: t("code.confirmNew.action"),
    }))) return;
    const made = await act.run(() => api.createCodeToken(projectId));
    if (!made) return;
    setToken(made.token);
    void q.refetch();
  };
  const remove = async () => {
    if (!(await confirm({
      title: t("code.confirmRemove.title"),
      body: t("code.confirmRemove.body"),
      action: t("code.confirmRemove.action"),
      cancel: t("code.confirmRemove.cancel"),
      danger: true,
    }))) return;
    const ok = await act.run(async () => {
      await api.deleteCodeToken(projectId);
      return true;
    });
    if (!ok) return;
    setToken(undefined);
    void q.refetch();
  };

  return (
    <section className="section anchor" id="code">
      <h2>{t("code.title")}</h2>
      <p className="muted section-hint">{t("code.intro")}</p>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {code && (
        <div className="card form">
          <div className="form-actions">
            <a className="btn" href={`${API_BASE}/projects/${projectId}/code/archive`} download>
              {t("code.download")}
            </a>
          </div>
          <h3>{t("code.getTitle")}</h3>
          <Command text={code.clone_command} />
          {code.push_commands && (
            <>
              <h3>{t("code.pushTitle")}</h3>
              <p className="field-hint">{code.untouched ? t("code.pushFirst") : t("code.pushLater")}</p>
              <Command text={code.push_commands.join("\n")} />
            </>
          )}
          <h3>{t("code.tokenTitle")}</h3>
          <p className="field-hint">{t("code.tokenHint")}</p>
          {code.local_certificate && (
            <p className="field-hint">
              <Trans t={t} i18nKey="code.certificate" components={{ goto: <Link to="/tutorials/code#trust-the-certificate" />, code: <span className="mono" /> }} />
            </p>
          )}
          {token ? (
            <>
              <p className="inline-warning">{t("code.tokenOnce")}</p>
              <Command text={token} />
            </>
          ) : (
            code.token_created_at && (
              <p className="small">
                {t("code.tokenMade")} <RelTime ts={code.token_created_at} />
                {code.token_used_at && (
                  <>
                    {" · "}
                    {t("code.tokenUsed")} <RelTime ts={code.token_used_at} />
                  </>
                )}
              </p>
            )
          )}
          <div className="form-actions">
            <button type="button" className="btn" disabled={act.busy} onClick={() => void make()}>
              {code.token_created_at ? t("code.newToken") : t("code.makeToken")}
            </button>
            {code.token_created_at && (
              <button type="button" className="btn btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void remove()}>
                {t("code.removeToken")}
              </button>
            )}
          </div>
          {act.error && <ErrorNote message={act.error} />}
        </div>
      )}
    </section>
  );
}

/** Something to copy into a terminal. */
function Command({ text }: { text: string }) {
  const { t } = useTranslation("common");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
      /* clipboard unavailable: the text stays on screen to copy by hand */
    }
  };
  return (
    <div className="command">
      <pre className="mono">{text}</pre>
      <button type="button" className="btn btn-small" onClick={() => void copy()}>
        {copied ? t("artifact.copied") : t("artifact.copy")}
      </button>
    </div>
  );
}
