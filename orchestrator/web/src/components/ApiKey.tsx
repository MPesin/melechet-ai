import { useRef, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../api/client";
import type { ApiKey, ApiKeys } from "../api/types";
import { useQuery } from "../hooks/useQuery";
import { useAction, useMissing } from "../hooks/util";
import { useConfirm } from "./Confirm";
import { Badge, ErrorNote, Field, Loading, MissingNote, RelTime } from "./ui";

/** The Settings section where a person saves, replaces or removes their own API key for each model provider. */
export function ApiKeysSection() {
  const { t } = useTranslation("settings");
  const q = useQuery(() => api.getApiKeys(), []);
  const act = useAction();
  const saved = q.data?.keys.filter((k) => k.set) ?? [];

  const use = async (provider: string) => {
    const next = await act.run(() => api.setDefaultProvider(provider));
    if (next) q.setData(next);
  };

  return (
    <section className="card form settings-form">
      <h2>{t("apiKey.title")}</h2>
      <p className="muted section-hint">{t("apiKey.intro")}</p>
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data?.keys.map((k) => <ProviderKey key={k.provider} info={k} onChanged={q.setData} />)}
      {saved.length > 1 && (
        <Field label={t("apiKey.default")} hint={t("apiKey.defaultHint")}>
          <select
            value={saved.find((k) => k.default)?.provider}
            disabled={act.busy}
            onChange={(e) => void use(e.target.value)}
          >
            {saved.map((k) => (
              <option key={k.provider} value={k.provider}>
                {k.name}
              </option>
            ))}
          </select>
        </Field>
      )}
      {act.error && <ErrorNote message={act.error} />}
    </section>
  );
}

function ProviderKey({ info, onChanged }: { info: ApiKey; onChanged: (next: ApiKeys) => void }) {
  const { t } = useTranslation(["settings", "common"]);
  const act = useAction();
  const [key, setKey] = useState("");
  const [open, setOpen] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const need = useMissing(key.trim() === "" ? t("apiKey.missing") : undefined);
  const confirm = useConfirm();
  const { provider, name } = info;

  const run = async (change: () => Promise<ApiKeys>) => {
    const next = await act.run(change);
    if (!next) return;
    onChanged(next);
    setKey("");
    setOpen(false);
  };
  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy || !need.check(input.current)) return;
    await run(() => api.setApiKey(provider, key.trim()));
  };
  const remove = async () => {
    if (!(await confirm({
      title: t("apiKey.confirmRemove.title", { name }),
      body: t("apiKey.confirmRemove.body"),
      action: t("apiKey.confirmRemove.action"),
      cancel: t("apiKey.confirmRemove.cancel"),
      danger: true,
    }))) return;
    await run(() => api.deleteApiKey(provider));
  };

  return (
    <div className="form">
      <h3>{name}</h3>
      {info.set && (
        <p>
          <span className="mono">
            {info.prefix}…{info.last4}
          </span>{" "}
          <Badge tone={info.status === "valid" ? "success" : "danger"} label={t(`apiKey.status.${info.status ?? "valid"}`)} />{" "}
          {info.checked_at && (
            <span className="muted small">
              {t("apiKey.checked")} <RelTime ts={info.checked_at} />
            </span>
          )}
        </p>
      )}
      {info.status === "invalid" && <p className="inline-warning">{t("apiKey.invalidHelp", { name })}</p>}
      {info.status === "out_of_credit" && <p className="inline-warning">{t("apiKey.creditHelp", { name })}</p>}
      {open ? (
        <form className="form" noValidate onSubmit={(e) => void save(e)}>
          <p className="field-hint">
            <Trans
              t={t}
              i18nKey="apiKey.create"
              values={{ name }}
              components={{ console: <a href={info.console_url} target="_blank" rel="noreferrer" /> }}
            />
          </p>
          <Field label={t("apiKey.label", { name })} hint={t("apiKey.hint", { prefix: info.prefix })}>
            <input
              ref={input}
              type="password"
              className="mono"
              value={key}
              onChange={(e) => setKey(e.target.value)}
              placeholder={`${info.prefix}…`}
              autoComplete="off"
              autoCapitalize="off"
              autoCorrect="off"
              spellCheck={false}
            />
          </Field>
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={act.busy}>
              {act.busy ? t("apiKey.checking", { name }) : t("apiKey.save")}
            </button>
            <button
              type="button"
              className="btn btn-ghost"
              disabled={act.busy}
              onClick={() => {
                setOpen(false);
                need.reset();
              }}
            >
              {t("common:actions.cancel")}
            </button>
            <MissingNote note={need.note} id={need.id} />
          </div>
        </form>
      ) : (
        <div className="form-actions">
          {info.set && info.status !== "valid" && (
            <button type="button" className="btn btn-primary" disabled={act.busy} onClick={() => void run(() => api.checkApiKey(provider))}>
              {act.busy ? t("apiKey.checking", { name }) : t("apiKey.checkAgain")}
            </button>
          )}
          <button type="button" className="btn" disabled={act.busy} onClick={() => setOpen(true)}>
            {info.set ? t("apiKey.replace", { name }) : t("apiKey.add", { name })}
          </button>
          {info.set && (
            <button type="button" className="btn btn-ghost btn-danger-text" disabled={act.busy} onClick={() => void remove()}>
              {t("apiKey.remove", { name })}
            </button>
          )}
        </div>
      )}
      {act.error && <ErrorNote message={act.error} />}
    </div>
  );
}

/** Shown where work is started, to a person who has not saved a usable key. */
export function ApiKeyNotice() {
  const { t } = useTranslation("settings");
  const q = useQuery(() => api.getApiKeys(), []);
  if (!q.data || q.data.ready) return null;
  const key = q.data.keys.some((k) => k.set) ? "apiKey.noticeBroken" : "apiKey.noticeMissing";
  return (
    <p className="inline-warning">
      <Trans t={t} i18nKey={key} components={{ goto: <Link to="/settings" /> }} />
    </p>
  );
}
