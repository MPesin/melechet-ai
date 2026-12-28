import { useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../api/client";
import type { Agent, ModelCatalog } from "../api/types";
import { useAction } from "../hooks/util";
import { formatUSD } from "../lib/format";
import { ErrorNote, Field, InfoTip } from "./ui";

const AUTO = "";

/** On the Admin page: the model each tier stands for, for what follows a tier. */
export function ModelsSection({
  catalog,
  agents,
  onChanged,
}: {
  catalog: ModelCatalog;
  agents: readonly Agent[];
  onChanged: (next: ModelCatalog) => void;
}) {
  const { t } = useTranslation(["fleet", "common"]);
  const act = useAction();
  // What was chosen but not saved, by default and provider. AUTO follows the newest.
  const [picked, setPicked] = useState<Record<string, string>>({});
  const [saved, setSaved] = useState(false);
  const rows = catalog.tiers.flatMap((x) =>
    x.choices.map((c) => ({ id: `${x.tier} ${c.provider}`, tier: x.tier, choice: c, now: c.automatic ? AUTO : c.model.id })),
  );
  const changed = rows.filter((r) => picked[r.id] !== undefined && picked[r.id] !== r.now);

  // Only a real change of the models drops an unsaved choice, not a refresh.
  const current = rows.map((r) => r.now).join(" ");
  useEffect(() => setPicked({}), [current]);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (changed.length === 0 || act.busy) return;
    const next = await act.run(() =>
      api.setModelTiers(
        changed.map((r) => ({ tier: r.tier, provider: r.choice.provider, ...(picked[r.id] !== AUTO && { model: picked[r.id] }) })),
      ),
    );
    if (next) {
      onChanged(next);
      setSaved(true);
    }
  };

  return (
    <section className="section">
      <h2>
        {t("models.title")}
        <InfoTip topic={t("models.title")}>{t("models.intro")}</InfoTip>
      </h2>
      <form className="card form" onSubmit={(e) => void save(e)}>
        <div className="model-tiers">
          {catalog.tiers.map((x) => {
            const users = agents.filter((a) => a.model_choice === x.tier && a.stage !== "retired");
            return (
              <div key={x.tier} className="model-tier">
                <h3>{t(`tier.${x.tier}`)}</h3>
                {rows
                  .filter((r) => r.tier === x.tier)
                  .map(({ id, choice, now }) => {
                    const value = picked[id] ?? now;
                    const newest = choice.options[0] ?? choice.model;
                    const options = choice.options.some((o) => o.id === choice.model.id) ? choice.options : [choice.model, ...choice.options];
                    const shown = value === AUTO ? (choice.automatic ? choice.model : newest) : options.find((o) => o.id === value) ?? choice.model;
                    return (
                      <div key={id}>
                        <Field label={choice.provider_name}>
                          <select
                            value={value}
                            onChange={(e) => {
                              setSaved(false);
                              setPicked((prev) => ({ ...prev, [id]: e.target.value }));
                            }}
                          >
                            <option value={AUTO}>{t("models.newest", { name: (choice.automatic ? choice.model : newest).name })}</option>
                            {options.map((o) => (
                              <option key={o.id} value={o.id}>
                                {t("models.always", { name: o.name })}
                              </option>
                            ))}
                          </select>
                        </Field>
                        <span className="field-hint">
                          {shown.input_usd === undefined || shown.output_usd === undefined
                            ? t("models.priceUnknown", { name: choice.provider_name })
                            : t("models.price", { input: formatUSD(shown.input_usd), output: formatUSD(shown.output_usd) })}
                        </span>
                      </div>
                    );
                  })}
                <span className="field-hint">
                  {users.length === 0 ? (
                    t("models.nobody")
                  ) : (
                    <>
                      {t("models.usedBy")}{" "}
                      {users.map((a, i) => (
                        <span key={a.slug}>
                          {i > 0 && ", "}
                          <Link to={`/fleet/agents/${encodeURIComponent(a.slug)}`}>@{a.slug}</Link>
                        </span>
                      ))}
                    </>
                  )}
                </span>
              </div>
            );
          })}
        </div>
        {catalog.note && <p className="field-hint">{catalog.note}</p>}
        {act.error && <ErrorNote message={act.error} />}
        <div className="form-actions">
          <button type="submit" className="btn btn-primary" disabled={changed.length === 0 || act.busy}>
            {act.busy ? t("common:actions.saving") : t("models.save")}
          </button>
          <span className="muted" role="status">
            {saved && changed.length === 0 && t("models.saved")}
          </span>
        </div>
      </form>
    </section>
  );
}

/** What an agent runs on: a tier, or one exact model. */
export function ModelSelect({ value, onChange, catalog }: { value: string; onChange: (v: string) => void; catalog: ModelCatalog }) {
  const { t } = useTranslation("fleet");
  const listed = catalog.available.some((m) => m.id === value) || catalog.tiers.some((x) => x.tier === value);
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)}>
      {!listed && <option value={value}>{value}</option>}
      {[...new Set(catalog.available.map((m) => m.provider_name))].map((provider) => (
        <optgroup key={provider} label={t("agentForm.modelExact", { provider })}>
          {catalog.available
            .filter((m) => m.provider_name === provider)
            .map((m) => (
              <option key={m.id} value={m.id}>
                {m.name}
              </option>
            ))}
        </optgroup>
      ))}
      <optgroup label={t("agentForm.modelTiers")}>
        {catalog.tiers.map((x) => (
          <option key={x.tier} value={x.tier}>
            {t("agentForm.tierNow", { tier: t(`tier.${x.tier}`), model: x.model.name })}
          </option>
        ))}
      </optgroup>
    </select>
  );
}
