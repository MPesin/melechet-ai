import { useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate } from "react-router-dom";
import { api, errorMessage } from "../api/client";
import type { Project, ProjectCreate } from "../api/types";
import { MyInvitations } from "../components/Accounts";
import { ApiKeyNotice } from "../components/ApiKey";
import { BriefFields, briefDraftEmpty, emptyBriefDraft, submitBrief } from "../components/Briefs";
import { Badge, BudgetBar, Empty, ErrorNote, Field, Loading, MissingNote } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useAction, useDebounced, useLeaveGuard, useMissing } from "../hooks/util";

export function ProjectsPage() {
  const { t } = useTranslation("projects");
  const q = useQuery(() => api.listProjects(), []);
  const projects = q.data ?? [];
  // A ticket moving on changes the counts and the spend; being added to or
  // removed from a project changes the list.
  const refresh = useDebounced(() => void q.refetch(), 800);
  useStream(
    {},
    {
      onEvent: (ev) => {
        if (ev.kind === "activity" && (ev.activity === "ticket" || ev.activity === "project")) refresh();
      },
      onReconnect: refresh,
    },
  );

  return (
    <div className="page">
      <div className="page-head">
        <h1>{t("list.title")}</h1>
        <Link to="/projects/new" className="btn btn-primary">
          {t("list.newProject")}
        </Link>
      </div>

      <ApiKeyNotice />
      <MyInvitations onJoined={() => void q.refetch()} />
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && projects.length === 0 && (
        <Empty title={t("list.emptyTitle")}>{t("list.emptyBody")}</Empty>
      )}

      <ul className="card-grid">
        {projects.map((p) => (
          <li key={p.id}>
            <Link to={`/projects/${p.id}`} className="card card-link project-card">
              <h2>{p.name}</h2>
              <TicketCounts project={p} />
              <p className={`project-desc${p.description ? "" : " muted"}`}>
                {p.description || t("list.noDescription")}
              </p>
              <BudgetBar spent={p.spent_usd} budget={p.budget_usd} />
            </Link>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Where the agents wait for the person, and where they are at work. Says nothing when both are none. */
function TicketCounts({ project: p }: { project: Project }) {
  const { t } = useTranslation("projects");
  if (p.tickets_needing_you === 0 && p.tickets_working === 0) return null;
  return (
    <p className="project-counts">
      {p.tickets_needing_you > 0 && (
        <Badge tone="attention" label={t("list.needYou", { count: p.tickets_needing_you })} />
      )}{" "}
      {p.tickets_working > 0 && <Badge tone="active" label={t("list.working", { count: p.tickets_working })} />}
    </p>
  );
}

export function NewProjectPage() {
  const { t } = useTranslation("projects");
  return (
    <div className="page page-narrow">
      <div className="page-head">
        <h1>{t("newProject.title")}</h1>
      </div>
      <NewProjectForm />
    </div>
  );
}

function NewProjectForm() {
  const { t } = useTranslation(["projects", "common"]);
  const navigate = useNavigate();
  const act = useAction();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [gitUrl, setGitUrl] = useState("");
  const [testCommand, setTestCommand] = useState("");
  const [budget, setBudget] = useState("");
  const [brief, setBrief] = useState(emptyBriefDraft);
  const hasBrief = !briefDraftEmpty(brief);

  const budgetNum = budget.trim() === "" ? undefined : Number(budget);
  const budgetValid = budgetNum === undefined || (Number.isFinite(budgetNum) && budgetNum >= 0);
  const need = useMissing(
    name.trim() === "" ? t("newProject.nameMissing") : !budgetValid ? t("newProject.budgetInvalid") : undefined,
  );
  const nameInput = useRef<HTMLInputElement>(null);
  const budgetInput = useRef<HTMLInputElement>(null);
  const more = useRef<HTMLDetailsElement>(null);

  const dirty =
    name.trim() !== "" ||
    description.trim() !== "" ||
    gitUrl.trim() !== "" ||
    testCommand.trim() !== "" ||
    budget.trim() !== "" ||
    hasBrief;
  const guard = useLeaveGuard(dirty, {
    title: t("newProject.leaveWarning.title"),
    body: t("newProject.leaveWarning.body"),
    action: t("newProject.leaveWarning.action"),
    cancel: t("newProject.leaveWarning.cancel"),
  });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (act.busy) return;
    // The budget is under a fold: open it so the field can take the focus.
    if (name.trim() !== "" && !budgetValid && more.current) more.current.open = true;
    if (!need.check(name.trim() === "" ? nameInput.current : budgetInput.current)) return;
    const body: ProjectCreate = { name: name.trim() };
    if (description.trim()) body.description = description.trim();
    if (gitUrl.trim()) body.git_url = gitUrl.trim();
    if (testCommand.trim()) body.test_command = testCommand.trim();
    if (budgetNum !== undefined) body.budget_usd = budgetNum;
    const created = await act.run(async () => {
      const project = await api.createProject(body);
      if (!hasBrief) return { project, hash: "" };
      try {
        const b = await submitBrief(project.id, brief);
        return { project, hash: `#brief-${b.id}` };
      } catch (e) {
        // The project exists; say what went wrong and let them add the brief there.
        window.alert(t("newProject.briefFailed", { error: errorMessage(e) }));
        return { project, hash: "#briefs" };
      }
    });
    if (!created) return;
    guard.allowNext();
    navigate(`/projects/${created.project.id}${created.hash}`);
  };

  return (
    // noValidate: useMissing says what is missing, not the browser's popups.
    <form className="card form" noValidate onSubmit={(e) => void submit(e)}>
      <Field label={t("newProject.name")}>
        <input ref={nameInput} value={name} onChange={(e) => setName(e.target.value)} aria-required="true" autoFocus />
      </Field>
      <Field label={t("newProject.description")} hint={t("newProject.descriptionHint")}>
        <textarea rows={3} value={description} onChange={(e) => setDescription(e.target.value)} />
      </Field>
      <BriefFields
        draft={brief}
        onChange={setBrief}
        label={t("newProject.briefLabel")}
        hint={t("newProject.briefHint")}
      />
      <details className="disclosure-plain" ref={more}>
        <summary>{t("newProject.more")}</summary>
      <Field label={t("newProject.gitUrl")} hint={t("newProject.gitUrlHint")}>
        <input
          type="url"
          inputMode="url"
          placeholder={t("newProject.gitUrlPlaceholder")}
          value={gitUrl}
          onChange={(e) => setGitUrl(e.target.value)}
        />
      </Field>
      <div className="form-row">
        <Field label={t("newProject.testCommand")} hint={t("newProject.testCommandHint")}>
          <input
            className="mono"
            placeholder={t("newProject.testCommandPlaceholder")}
            value={testCommand}
            onChange={(e) => setTestCommand(e.target.value)}
            autoCapitalize="off"
            autoCorrect="off"
            spellCheck={false}
          />
        </Field>
        <Field label={t("newProject.budget")} hint={t("newProject.budgetHint")}>
          <input
            type="number"
            inputMode="decimal"
            min="0"
            step="any"
            ref={budgetInput}
            value={budget}
            onChange={(e) => setBudget(e.target.value)}
            aria-invalid={!budgetValid}
          />
        </Field>
      </div>
      </details>
      {act.error && <ErrorNote message={act.error} />}
      <div className="form-actions">
        <button type="submit" className="btn btn-primary" disabled={act.busy}>
          {act.busy ? t("newProject.creating") : hasBrief ? t("newProject.createAndPropose") : t("newProject.create")}
        </button>
        <button type="button" className="btn" onClick={() => navigate("/")} disabled={act.busy}>
          {t("common:actions.cancel")}
        </button>
        <MissingNote note={need.note} id={need.id} />
      </div>
    </form>
  );
}
