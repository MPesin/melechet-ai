import { useEffect, useRef, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { api } from "../api/client";
import type { Agent, AgentStage } from "../api/types";
import { AGENT_STAGES } from "../api/types";
import { AgentForm } from "../components/AgentForm";
import { Chip, ErrorNote, Field, Loading, MissingNote, Money, Prose, RelTime, StatusBadge } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useAction, useDebounced, useMissing } from "../hooks/util";
import { formatCount, humanize } from "../lib/format";
import { statusLabel } from "../lib/tickets";

export function AgentPage() {
  const { t } = useTranslation(["fleet", "common"]);
  const { slug = "" } = useParams();
  const q = useQuery(() => api.getAgent(slug), [slug]);
  // The edit icon in the Fleet page's list opens the form directly; from
  // there, saving or cancelling goes back to the list.
  const fromList = useSearchParams()[0].has("edit");
  const navigate = useNavigate();
  const [editing, setEditing] = useState(fromList);
  const done = () => (fromList ? navigate("/fleet") : setEditing(false));
  const refresh = useDebounced(() => void q.refetch(), 800);

  useStream(
    {},
    {
      onEvent: (ev) => {
        if (ev.kind === "activity" && (ev.activity === "agent" || ev.activity === "run")) refresh();
      },
      onReconnect: refresh,
    },
  );

  if (q.loading) return <Loading />;
  const a = q.data;
  if (!a) {
    return (
      <div className="page">
        <ErrorNote message={q.error ?? t("agentPage.notFound")} onRetry={() => void q.refetch()} />
        <Link to="/fleet">{t("agentPage.backToFleet")}</Link>
      </div>
    );
  }

  return (
    <div className="page">
      <nav className="crumbs" aria-label={t("common:nav.breadcrumb")}>
        <Link to="/fleet">{t("common:nav.fleet")}</Link>
        <span aria-hidden="true">/</span>
        <span>{a.slug}</span>
      </nav>
      <div className="page-head page-head-stack">
        <div>
          <h1>{a.name}</h1>
          <div className="ticket-head-meta">
            <span className="muted">@{a.slug}</span>
            <StatusBadge status={a.stage} />
            {!a.approved && <span className="tag tag-warning">{t("notApproved")}</span>}
            {a.edited && <Chip title={t("agentPage.editedTip")}>{t("agentPage.edited")}</Chip>}
            {a.review_due && <span className="tag tag-warning">{t("reviewDue")}</span>}
          </div>
        </div>
        {a.can_change && !editing && (
          <button type="button" className="btn btn-primary" onClick={() => setEditing(true)}>
            {t("agentPage.edit")}
          </button>
        )}
      </div>
      {q.error && <ErrorNote message={t("agentPage.couldNotRefresh", { error: q.error })} />}

      <div className="agent-layout">
        {editing && a.can_change ? (
          <AgentForm
            key={a.slug}
            agent={a}
            onSaved={(next) => {
              q.setData(next);
              void done();
            }}
            onCancel={() => void done()}
          />
        ) : (
        <div className="card">
          <h2>{t("agentPage.purpose")}</h2>
          <Prose text={a.purpose} />
          {a.stage === "retired" && a.retire_reason && (
            <div className="note note-warning">
              <span className="note-text">
                <Trans
                  t={t}
                  i18nKey="agentPage.retired"
                  values={{ reason: a.retire_reason }}
                  components={{ strong: <strong /> }}
                />
              </span>
            </div>
          )}
          <dl className="kv">
            <dt>{t("agentPage.fields.role")}</dt>
            <dd>{t(`role.${a.role}`, { defaultValue: humanize(a.role) })}</dd>
            <dt>{t("agentPage.fields.owner")}</dt>
            <dd>{a.owner || <span className="text-danger">{t("agentPage.fields.noOwner")}</span>}</dd>
            <dt>{t("agentPage.fields.model")}</dt>
            <dd className="mono">
              {a.model} <span className="muted">{t("agentPage.fields.provider", { provider: a.provider })}</span>
              {a.role === "implementer" && a.planner_picks_model && (
                <div className="field-hint">{t("agentPage.plannerPicks")}</div>
              )}
            </dd>
            <dt>{t("agentPage.fields.image")}</dt>
            <dd className="mono break">{a.image || t("common:format.none")}</dd>
            <dt>{t("agentPage.fields.skills")}</dt>
            <dd className="chips">
              {a.skills.length === 0 ? <span className="muted">{t("agentPage.fields.none")}</span> : a.skills.map((s) => <Chip key={s}>{s}</Chip>)}
            </dd>
            <dt>{t("agentPage.fields.tools")}</dt>
            <dd className="chips">
              {a.tools.length === 0 ? <span className="muted">{a.role === "reporter" ? t("agentPage.fields.none") : t("agentPage.fields.allTools")}</span> : a.tools.map((tool) => <Chip key={tool}>{tool}</Chip>)}
            </dd>
            <dt>{t("agentPage.fields.approved")}</dt>
            <dd>{a.approved ? t("yes") : t("no")}</dd>
            <dt>{t("agentPage.fields.created")}</dt>
            <dd>
              <Trans
                t={t}
                i18nKey="agentPage.fields.createdBy"
                values={{ who: t(`createdBy.${a.created_by}`, { defaultValue: humanize(a.created_by).toLowerCase() }) }}
                components={{ time: <RelTime ts={a.created_at} /> }}
              />
            </dd>
            <dt>{t("agentPage.fields.runs")}</dt>
            <dd className="num">
              {formatCount(a.runs)}
              <span className={a.failed_runs > 0 ? "text-danger" : "muted"}>
                {t("agentPage.fields.failed", { failed: formatCount(a.failed_runs) })}
              </span>
            </dd>
            <dt>{t("agentPage.fields.cost")}</dt>
            <dd>
              <Money value={a.cost_usd} />
            </dd>
          </dl>
          <details className="disclosure" open>
            <summary>{t("agentPage.instructions")}</summary>
            <pre className="pre pre-wrap">{a.instructions || t("agentPage.noInstructions")}</pre>
          </details>
        </div>
        )}

        {a.can_change ? (
          <StageControl agent={a} onChanged={(next) => q.setData(next)} />
        ) : (
          <p className="muted">{a.created_by === "system" ? t("agentPage.stageAdminOnly") : t("agentPage.stageOwnerOnly")}</p>
        )}
      </div>
    </div>
  );
}

function StageControl({ agent, onChanged }: { agent: Agent; onChanged: (a: Agent) => void }) {
  const { t } = useTranslation(["fleet", "common"]);
  const act = useAction();
  const [stage, setStage] = useState<AgentStage>(agent.stage);
  const [reason, setReason] = useState("");

  useEffect(() => {
    setStage(agent.stage);
    setReason("");
  }, [agent.slug, agent.stage]);

  const stageLabel = (s: AgentStage) => statusLabel(s);
  const retiring = stage === "retired";
  const changed = stage !== agent.stage;
  const need = useMissing(retiring && reason.trim() === "" ? t("stageControl.reasonMissing") : undefined);
  const reasonInput = useRef<HTMLTextAreaElement>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!changed || act.busy || !need.check(reasonInput.current)) return;
    const next = await act.run(() => api.setAgentStage(agent.slug, stage, reason.trim() || undefined));
    if (next) onChanged(next);
  };

  return (
    <form className="card form stage-form" onSubmit={(e) => void submit(e)}>
      <h2>{t("stageControl.title")}</h2>
      <p className="muted small">
        <Trans
          t={t}
          i18nKey="stageControl.current"
          values={{ stage: t(`stageInline.${agent.stage}`, { defaultValue: humanize(agent.stage).toLowerCase() }) }}
          components={{ strong: <strong /> }}
        />
      </p>
      <Field label={t("stageControl.moveTo")}>
        <select value={stage} onChange={(e) => setStage(e.target.value as AgentStage)}>
          {AGENT_STAGES.map((s) => (
            <option key={s} value={s}>
              {s === agent.stage ? t("stageControl.optionCurrent", { stage: stageLabel(s) }) : stageLabel(s)}
            </option>
          ))}
        </select>
      </Field>
      {changed && (
        <Field label={retiring ? t("stageControl.reasonRequired") : t("stageControl.reasonOptional")}>
          <textarea
            ref={reasonInput}
            rows={2}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            aria-required={retiring}
          />
        </Field>
      )}
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className={`btn ${retiring ? "btn-danger" : "btn-primary"}`} disabled={!changed || act.busy}>
          {act.busy ? t("common:actions.saving") : retiring ? t("stageControl.retire") : t("stageControl.change")}
        </button>
        <MissingNote note={need.note} id={need.id} />
      </div>
    </form>
  );
}
