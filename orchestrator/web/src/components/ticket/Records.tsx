import { useTranslation } from "react-i18next";
import i18n from "../../i18n";
import type { Artifact, Decision } from "../../api/types";
import type { Query } from "../../hooks/useQuery";
import { artifactMark, sortArtifacts } from "../../lib/artifacts";
import { humanize } from "../../lib/format";
import { useProjectScope } from "../ProjectScope";
import { Chip, Empty, ErrorNote, Loading, PathText, Prose, RelTime } from "../ui";
import { Icon } from "../icons";

/** Narrow a list to one task, and stay silent when there is nothing to show. */
type Scope = { taskKey?: string; hideEmpty?: boolean };

// The kinds of working document the engine records; anything else is shown as its code.
const KINDS = ["story", "plan", "handoff", "review", "security", "integration"] as const;
type Kind = (typeof KINDS)[number];

function kindLabel(kind: string): string {
  return (KINDS as readonly string[]).includes(kind) ? i18n.t(`tickets:records.kind.${kind as Kind}`) : humanize(kind);
}

export function Decisions({ q, taskKey, hideEmpty }: { q: Query<Decision[]> } & Scope) {
  const { t } = useTranslation("tickets");
  const list = (q.data ?? []).filter((d) => !taskKey || d.task_key === taskKey);
  if (hideEmpty && list.length === 0) return null;
  return (
    <div className="records">
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && list.length === 0 && (
        <Empty title={t("records.noDecisions")}>{t("records.noDecisionsHint")}</Empty>
      )}
      {list.map((d) => (
        <details key={d.id} className="card disclosure record">
          <summary>
            <span className="record-title">{d.title}</span>
            <span className="record-meta muted small">
              @{d.agent_slug}
              {d.task_key ? ` · ${d.task_key}` : ""} · <RelTime ts={d.created_at} />
            </span>
          </summary>
          <h4>{t("records.decision")}</h4>
          <Prose text={d.decision} />
          <h4>{t("records.rationale")}</h4>
          <Prose text={d.rationale} />
          {d.alternatives && (
            <>
              <h4>{t("records.alternatives")}</h4>
              <Prose text={d.alternatives} />
            </>
          )}
        </details>
      ))}
    </div>
  );
}

/**
 * The files the agents produced for this ticket: what the customer asked for.
 * Choosing one opens it in the panel beside the page.
 */
export function Files({ q, compact = false, taskKey }: { q: Query<Artifact[]>; compact?: boolean } & Scope) {
  const { t } = useTranslation("tickets");
  const list = sortArtifacts((q.data ?? []).filter((a) => a.kind === "file" && (!taskKey || a.task_key === taskKey)));
  if (compact && list.length === 0) return null;
  const main = list.filter((a) => !a.supporting);
  const supporting = list.filter((a) => a.supporting);
  return (
    <div className="records">
      {!compact && q.loading && <Loading />}
      {!compact && q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && list.length === 0 && (
        <Empty title={t("records.noArtifacts")}>{t("records.noArtifactsHint")}</Empty>
      )}
      {main.length > 0 && <FileRows list={main} />}
      {supporting.length > 0 && (
        <details className="disclosure supporting-files" open={main.length === 0}>
          <summary>
            {t("records.supportingFiles", { count: supporting.length })}
          </summary>
          <FileRows list={supporting} />
        </details>
      )}
    </div>
  );
}

function FileRows({ list }: { list: Artifact[] }) {
  const scope = useProjectScope();
  return (
    <ul className="rows file-rows">
      {list.map((a) => (
        <li key={a.id}>
          <button
            type="button"
            className="row row-link file-row"
            aria-pressed={scope.openArtifact?.id === a.id}
            onClick={() => scope.showArtifact(a)}
          >
            <span className="artifact-kind" aria-hidden="true">
              <Icon name={artifactMark(a)} size={14} />
            </span>
            <span className="file-name mono">
              <PathText path={a.name} />
            </span>
            <span className="record-meta muted small">
              {a.task_key ? `${a.task_key} · ` : ""}
              <RelTime ts={a.created_at} />
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

/** Working documents of the agents' process: stories, plans, handoffs, reviews. */
export function Artifacts({ q, taskKey, hideEmpty }: { q: Query<Artifact[]> } & Scope) {
  const { t } = useTranslation("tickets");
  const list = (q.data ?? []).filter((a) => a.kind !== "file" && (!taskKey || a.task_key === taskKey));
  if (hideEmpty && list.length === 0) return null;
  return (
    <div className="records">
      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
      {q.data && list.length === 0 && (
        <Empty title={t("records.noDocuments")}>{t("records.noDocumentsHint")}</Empty>
      )}
      {list.map((a) => (
        <details key={a.id} className="card disclosure record">
          <summary>
            <span className="record-title">
              <Chip>{kindLabel(a.kind)}</Chip> {a.name}
            </span>
            <span className="record-meta muted small">
              {a.task_key ? `${a.task_key} · ` : ""}
              <RelTime ts={a.created_at} />
            </span>
          </summary>
          <pre className="pre pre-wrap">{a.content}</pre>
        </details>
      ))}
    </div>
  );
}
