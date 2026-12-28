import { useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { api } from "../api/client";
import type { Agent, AgentUpdate } from "../api/types";
import { useQuery } from "../hooks/useQuery";
import { useAction, useLeaveGuard, useMissing } from "../hooks/util";
import { ModelSelect } from "./Models";
import { Choice } from "./ScheduleForm";
import { useConfirm } from "./Confirm";
import { ErrorNote, Field, Loading, MissingNote } from "./ui";

const list = (text: string) =>
  text
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);

/** Edits an agent. Only what changed is sent. */
export function AgentForm({ agent, onSaved, onCancel }: { agent: Agent; onSaved: (a: Agent) => void; onCancel: () => void }) {
  const { t } = useTranslation(["fleet", "common"]);
  const act = useAction();
  const models = useQuery(() => api.getModels(), []);
  // What the form started from: the page may refresh the agent meanwhile.
  const [start] = useState(agent);
  const [name, setName] = useState(start.name);
  const [purpose, setPurpose] = useState(start.purpose);
  const [instructions, setInstructions] = useState(start.instructions);
  const [model, setModel] = useState(start.model_choice);
  const [plannerPicks, setPlannerPicks] = useState(start.planner_picks_model);
  const [skills, setSkills] = useState(start.skills.join(", "));
  const [tools, setTools] = useState<readonly string[]>(start.tools);
  const nameInput = useRef<HTMLInputElement>(null);
  const purposeInput = useRef<HTMLTextAreaElement>(null);
  const skillsInput = useRef<HTMLInputElement>(null);
  const instructionsInput = useRef<HTMLTextAreaElement>(null);

  const builtIn = start.created_by === "system";
  const implementer = start.role === "implementer";

  const body: AgentUpdate = {};
  if (name.trim() !== start.name) body.name = name.trim();
  if (purpose.trim() !== start.purpose.trim()) body.purpose = purpose.trim();
  if (instructions.trim() !== start.instructions.trim()) body.instructions = instructions.trim();
  if (model !== start.model_choice) body.model = model;
  if (implementer && (body.model || plannerPicks !== start.planner_picks_model)) body.planner_picks_model = plannerPicks;
  if (!builtIn) {
    if (list(skills).join() !== start.skills.join()) body.skills = list(skills);
    if ([...tools].sort().join() !== [...start.tools].sort().join()) body.tools = [...tools];
  }
  const changed = Object.keys(body).length > 0;
  const guard = useLeaveGuard(changed, {
    title: t("agentForm.leave.title"),
    body: t("agentForm.leave.body"),
    action: t("agentForm.leave.action"),
    cancel: t("agentForm.leave.cancel"),
  });
  const confirm = useConfirm();

  const saved = (next: Agent) => {
    guard.allowNext();
    onSaved(next);
  };
  // Whoever picks a model wants the agent to run on it, in tickets too.
  const pickModel = (id: string) => {
    setModel(id);
    setPlannerPicks(false);
  };

  const [missing, field] =
    name.trim() === ""
      ? [t("agentForm.nameMissing"), nameInput]
      : purpose.trim() === ""
        ? [t("agentForm.purposeMissing"), purposeInput]
        : !builtIn && list(skills).length === 0
          ? [t("agentForm.skillsMissing"), skillsInput]
          : instructions.trim() === ""
            ? [t("agentForm.instructionsMissing"), instructionsInput]
            : [undefined, undefined];
  const need = useMissing(missing);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!changed || act.busy || !need.check(field?.current)) return;
    const next = await act.run(() => api.updateAgent(start.slug, body));
    if (next) saved(next);
  };

  const reset = async () => {
    if (act.busy) return;
    if (!(await confirm({
      title: t("agentForm.confirmReset.title", { slug: start.slug }),
      body: t("agentForm.confirmReset.body"),
      action: t("agentForm.confirmReset.action"),
      cancel: t("agentForm.confirmReset.cancel"),
      danger: true,
    }))) return;
    const next = await act.run(() => api.resetAgent(start.slug));
    if (next) saved(next);
  };

  const known = models.data?.tools ?? [];
  const offered = [...known, ...start.tools.filter((x) => !known.includes(x))];

  return (
    <form className="card form" noValidate onSubmit={(e) => void save(e)}>
      <h2>{t("agentForm.title", { slug: start.slug })}</h2>
      <p className="muted small">{t("agentForm.intro", { slug: start.slug })}</p>
      <Field label={t("agentForm.name")}>
        <input ref={nameInput} type="text" maxLength={60} value={name} onChange={(e) => setName(e.target.value)} aria-required />
      </Field>
      <Field label={t("agentForm.purpose")} hint={t("agentForm.purposeHint")}>
        <textarea ref={purposeInput} rows={3} maxLength={2000} value={purpose} onChange={(e) => setPurpose(e.target.value)} aria-required />
      </Field>
      {models.loading && <Loading />}
      {models.error && <ErrorNote message={models.error} onRetry={() => void models.refetch()} />}
      {models.data && (
        <>
          <Field label={t("agentForm.model")} hint={models.data.note ?? t("agentForm.modelHint")}>
            <ModelSelect value={model} onChange={pickModel} catalog={models.data} />
          </Field>
          {implementer && (
            <div className="field">
              <label className="agent-check">
                <input type="checkbox" checked={plannerPicks} onChange={(e) => setPlannerPicks(e.target.checked)} />
                <span>{t("agentForm.plannerPicks")}</span>
              </label>
              <span className="field-hint">{t("agentForm.plannerPicksHint")}</span>
            </div>
          )}
        </>
      )}
      {!builtIn && (
        <>
          <Field label={t("agentForm.skills")} hint={t("agentForm.skillsHint")}>
            <input ref={skillsInput} type="text" value={skills} onChange={(e) => setSkills(e.target.value)} aria-required />
          </Field>
          <fieldset className="sched-set field">
            <legend className="field-label">{t("agentForm.tools")}</legend>
            <div className="choices">
              {offered.map((tool) => (
                <Choice
                  key={tool}
                  type="checkbox"
                  name="agent-tools"
                  checked={tools.includes(tool)}
                  onChange={(on) => setTools((prev) => (on ? [...prev, tool] : prev.filter((x) => x !== tool)))}
                >
                  {tool}
                </Choice>
              ))}
            </div>
            <span className="field-hint">{t("agentForm.toolsHint")}</span>
          </fieldset>
        </>
      )}
      <Field label={t("agentForm.instructions")} hint={t("agentForm.instructionsHint")}>
        <textarea
          ref={instructionsInput}
          rows={18}
          maxLength={20000}
          value={instructions}
          onChange={(e) => setInstructions(e.target.value)}
          aria-required
        />
      </Field>
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary" disabled={!changed || act.busy}>
          {act.busy ? t("common:actions.saving") : t("common:actions.save")}
        </button>
        <button type="button" className="btn" disabled={act.busy} onClick={() => {
          guard.allowNext();
          onCancel();
        }}>
          {t("common:actions.cancel")}
        </button>
        {start.edited && (
          <button type="button" className="btn btn-ghost" disabled={act.busy} onClick={() => void reset()}>
            {t("agentForm.reset")}
          </button>
        )}
        <MissingNote note={need.note} id={need.id} />
      </div>
    </form>
  );
}
