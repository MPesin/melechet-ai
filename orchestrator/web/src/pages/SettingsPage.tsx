import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import { api } from "../api/client";
import type { User } from "../api/types";
import { DeleteAccountSection } from "../components/Accounts";
import { ApiKeysSection } from "../components/ApiKey";
import { SignInSection } from "../components/SignInSecurity";
import { ErrorNote, Field } from "../components/ui";
import { useAction } from "../hooks/util";
import { browserTimeZone, formatStart, setDisplayTimeZone } from "../lib/format";

function zones(): string[] {
  const intl = Intl as typeof Intl & { supportedValuesOf?: (key: string) => string[] };
  try {
    const list = intl.supportedValuesOf?.("timeZone") ?? [];
    return list.includes("UTC") ? list : ["UTC", ...list];
  } catch {
    return ["UTC"];
  }
}

/** The signed-in user's own settings. */
export function SettingsPage({ user }: { user: User }) {
  const { t } = useTranslation(["settings", "common"]);
  const act = useAction();
  const detected = browserTimeZone();
  const [saved, setSaved] = useState(user.timezone || detected);
  const [zone, setZone] = useState(saved);
  const [done, setDone] = useState(false);
  const [now, setNow] = useState(() => new Date());
  const all = useMemo(() => {
    const list = zones();
    return list.includes(saved) ? list : [saved, ...list];
  }, [saved]);

  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), 30_000);
    return () => window.clearInterval(id);
  }, []);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setDone(false);
    const next = await act.run(() => api.setTimezone(zone));
    if (next) {
      setSaved(next.timezone);
      setZone(next.timezone);
      setDisplayTimeZone(next.timezone);
      setDone(true);
    }
  };

  return (
    <div className="page page-narrow">
      <div className="page-head">
        <h1>{t("title")}</h1>
      </div>
      <ApiKeysSection />
      <SignInSection />
      <form className="card form settings-form" onSubmit={(e) => void save(e)}>
        <h2>{t("timezone.title")}</h2>
        <p className="muted section-hint">{t("timezone.intro")}</p>
        <Field label={t("timezone.label")} hint={t("timezone.now", { now: formatStart(now.toISOString(), zone) })}>
          <select value={zone} onChange={(e) => setZone(e.target.value)}>
            {all.map((z) => (
              <option key={z} value={z}>
                {z.replace(/_/g, " ")}
              </option>
            ))}
          </select>
        </Field>
        {zone !== detected && (
          <p className="muted small">
            <Trans
              t={t}
              i18nKey="timezone.browserReports"
              values={{ zone: detected.replace(/_/g, " ") }}
              components={{ use: <button type="button" className="link-btn" onClick={() => setZone(detected)} /> }}
            />
          </p>
        )}
        {act.error && <ErrorNote message={act.error} />}
        <div className="form-actions">
          <button type="submit" className="btn btn-primary" disabled={zone === saved || act.busy}>
            {act.busy ? t("common:actions.saving") : t("common:actions.save")}
          </button>
          {done && zone === saved && <span className="muted">{t("timezone.saved")}</span>}
        </div>
      </form>
      <DeleteAccountSection user={user} />
    </div>
  );
}
