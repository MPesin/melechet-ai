import { Trans, useTranslation } from "react-i18next";
import { api } from "../../api/client";
import type { Run } from "../../api/types";
import { useAction, useNow } from "../../hooks/util";
import { formatCount, formatDuration } from "../../lib/format";
import { purposeLabel } from "../../lib/tickets";
import { useConfirm } from "../Confirm";
import { Empty, ErrorNote, Loading, Money, Prose, RelTime, StatusBadge } from "../ui";
import { Transcript, type RunEventSource } from "./Transcript";

type Props = {
  runs: Run[] | undefined;
  loading: boolean;
  error: string | undefined;
  onRetry: () => void;
  selectedId: string | undefined;
  onSelect: (id: string | undefined) => void;
  onRunChanged: (run: Run) => void;
  subscribe: RunEventSource;
  reconnects: number;
};

function runSeconds(run: Run, now: number): number | undefined {
  if (!run.started_at) return undefined;
  const start = Date.parse(run.started_at);
  const end = run.finished_at ? Date.parse(run.finished_at) : run.status === "running" ? now : NaN;
  if (Number.isNaN(start) || Number.isNaN(end)) return undefined;
  return Math.max(0, (end - start) / 1000);
}

export function RunDuration({ run }: { run: Run }) {
  const now = useNow(run.status === "running" ? 1000 : 60_000);
  const s = runSeconds(run, now);
  const { t } = useTranslation();
  return <span className="num">{s === undefined ? t("format.none") : formatDuration(s)}</span>;
}

export function RunsPanel(props: Props) {
  const { t } = useTranslation("tickets");
  const { runs, loading, error, onRetry, selectedId, onSelect } = props;
  const list = [...(runs ?? [])].sort((a, b) => b.created_at.localeCompare(a.created_at));
  const selected = list.find((r) => r.id === selectedId);

  return (
    <div className={`runs${selected ? " runs-has-selection" : ""}`}>
      {loading && <Loading />}
      {error && <ErrorNote message={error} onRetry={onRetry} />}
      {runs && list.length === 0 && <Empty title={t("runs.none")}>{t("runs.noneHint")}</Empty>}

      {list.length > 0 && (
        <ul className="run-list">
          {list.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                className={`run-row${r.id === selectedId ? " run-row-selected" : ""}`}
                aria-pressed={r.id === selectedId}
                onClick={() => onSelect(r.id === selectedId ? undefined : r.id)}
              >
                <span className="run-row-main">
                  <span className="run-agent">@{r.agent_slug}</span>
                  <span className="muted">
                    {purposeLabel(String(r.purpose))}
                    {r.task_key ? ` · ${r.task_key}` : ""}
                  </span>
                </span>
                <StatusBadge status={r.status} />
                <span className="run-row-meta muted small">
                  <span className="mono">{r.model}</span>
                  <span title={t("runs.tokensTitle")} className="num">
                    {t("runs.tokens", { input: formatCount(r.input_tokens), output: formatCount(r.output_tokens) })}
                  </span>
                  <Money value={r.cost_usd} />
                  <RunDuration run={r} />
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}

      {selected && (
        <RunDetail
          run={selected}
          onClose={() => onSelect(undefined)}
          onRunChanged={props.onRunChanged}
          subscribe={props.subscribe}
          reconnects={props.reconnects}
        />
      )}
    </div>
  );
}

type DetailProps = Pick<Props, "onRunChanged" | "subscribe" | "reconnects"> & {
  run: Run;
  /** Leave out where the transcript is not shown in place of a list. */
  onClose?: () => void;
};

export function RunDetail({ run, onClose, onRunChanged, subscribe, reconnects }: DetailProps) {
  const { t } = useTranslation(["tickets", "common"]);
  const act = useAction();
  const confirm = useConfirm();

  const stop = async () => {
    if (!(await confirm({
      title: t("runs.confirmStop.title"),
      action: t("runs.confirmStop.action"),
      cancel: t("runs.confirmStop.cancel"),
      danger: true,
    }))) return;
    const next = await act.run(() => api.stopRun(run.id));
    if (next) onRunChanged(next);
  };

  return (
    <section className="run-detail card" aria-label={t("runs.transcriptLabel")}>
      <header className="run-detail-head">
        {onClose && (
          <button type="button" className="btn btn-small btn-ghost run-back" onClick={onClose}>
            {t("runs.allRuns")}
          </button>
        )}
        <div className="run-detail-title">
          <strong>@{run.agent_slug}</strong>
          <span className="muted">
            {purposeLabel(String(run.purpose))}
            {run.task_key ? ` · ${run.task_key}` : ""}
          </span>
          <StatusBadge status={run.status} />
        </div>
        <div className="run-detail-actions">
          {run.status === "running" && (
            <button type="button" className="btn btn-small btn-danger" disabled={act.busy} onClick={() => void stop()}>
              {act.busy ? t("runs.stopping") : t("runs.stop")}
            </button>
          )}
          {onClose && (
            <button
              type="button"
              className="btn btn-small btn-ghost run-close"
              onClick={onClose}
              aria-label={t("runs.closeTranscript")}
            >
              {t("common:actions.close")}
            </button>
          )}
        </div>
      </header>
      <div className="run-facts muted small">
        <span className="mono">
          {run.provider} / {run.model}
        </span>
        <span className="num">
          {t("runs.tokens", { input: formatCount(run.input_tokens), output: formatCount(run.output_tokens) })}
        </span>
        <span>
          <Money value={run.cost_usd} />
        </span>
        <span>
          {t("runs.turns", { count: run.turns })}
        </span>
        <span>
          <RunDuration run={run} />
        </span>
        <span>
          <Trans t={t} i18nKey="page.created" components={{ time: <RelTime ts={run.created_at} /> }} />
        </span>
      </div>
      {act.error && <ErrorNote message={act.error} />}
      {run.error && <ErrorNote message={run.error} />}
      <Transcript key={run.id} run={run} subscribe={subscribe} reconnects={reconnects} />
      {run.result && (
        <details className="disclosure run-result" open={run.status !== "running"}>
          <summary>{t("runs.result")}</summary>
          <Prose text={run.result} />
        </details>
      )}
    </section>
  );
}
