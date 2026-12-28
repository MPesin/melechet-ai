import { useId, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../api/client";
import { Icon } from "../components/icons";
import { RunDuration } from "../components/ticket/RunsPanel";
import { ScrollX } from "../components/ScrollX";
import { Empty, ErrorNote, InfoTip, Loading, Money, StatusBadge, useTipOffset } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useDebounced } from "../hooks/util";
import { formatCount, formatDuration, formatPercent, formatUSD, humanize } from "../lib/format";
import { purposeLabel, runPath } from "../lib/tickets";

/** Error rates above this share of runs get the warning style. */
const ERROR_RATE_WARNING = 0.05;

export function FleetPage() {
  const { t } = useTranslation(["fleet", "common"]);
  const summary = useQuery(() => api.getFleetSummary(), []);
  const agents = useQuery(() => api.listAgents(), []);

  const refresh = useDebounced(() => {
    void summary.refetch();
    void agents.refetch();
  }, 800);

  useStream(
    {},
    {
      onEvent: (ev) => {
        if (ev.kind === "activity" && (ev.activity === "run" || ev.activity === "agent")) refresh();
      },
      onReconnect: refresh,
    },
  );

  const s = summary.data;
  // Nothing ran in the last day: error rate and stuck runs would only be zeros.
  const quiet = s !== undefined && s.runs_24h === 0 && s.stuck_runs_24h === 0 && s.orphans_reaped === 0;
  const list = [...(agents.data ?? [])].sort((a, b) => a.slug.localeCompare(b.slug));

  return (
    <div className="page">
      <div className="page-head">
        <h1>
          {t("fleetPage.title")}
          <InfoTip topic={t("fleetPage.title")}>{t("fleetPage.intro")}</InfoTip>
        </h1>
      </div>
      <p className="muted fleet-intro">{t("fleetPage.summary")}</p>

      {summary.loading && <Loading />}
      {summary.error && <ErrorNote message={summary.error} onRetry={() => void summary.refetch()} />}

      {s && (
        <>
          {s.alerts.length > 0 && (
            <ul className="alerts" aria-label={t("fleetPage.alerts")}>
              {s.alerts.map((a, i) => (
                <li key={i} className="note note-warning">
                  <span className="note-text">{a}</span>
                </li>
              ))}
            </ul>
          )}

          <div className="tiles tiles-lead">
            <Tile
              label={t("fleetPage.tiles.spendToday.label")}
              value={formatUSD(s.spend_today_usd)}
              hint={t("fleetPage.tiles.spendToday.hint")}
              tip={t("fleetPage.tiles.spendToday.tip")}
            />
            <Tile
              label={t("fleetPage.tiles.spendMonth.label")}
              value={formatUSD(s.spend_month_usd)}
              hint={t("fleetPage.tiles.spendMonth.hint")}
              tip={t("fleetPage.tiles.spendMonth.tip")}
            />
            <Tile
              label={t("fleetPage.tiles.runningNow.label")}
              value={formatCount(s.running_runs)}
              hint={t("fleetPage.tiles.runningNow.hint", { count: s.runs_24h, runs: formatCount(s.runs_24h) })}
              tip={t("fleetPage.tiles.runningNow.tip")}
            />
          </div>
          <div className="tiles tiles-health">
            <Tile
              label={t("fleetPage.tiles.agentsOwned.label")}
              value={
                <>
                  {formatCount(s.agents_owned)}
                  <span className="tile-of">{t("fleetPage.tiles.agentsOwned.of", { total: formatCount(s.agents_total) })}</span>
                </>
              }
              warn={s.agents_owned < s.agents_total}
              tip={t("fleetPage.tiles.agentsOwned.tip")}
              hint={
                s.agents_owned < s.agents_total
                  ? t("fleetPage.tiles.agentsOwned.withoutOwner", { count: s.agents_total - s.agents_owned })
                  : t("fleetPage.tiles.agentsOwned.allOwned")
              }
            />
            {quiet ? (
              <Tile
                className="tile-quiet"
                label={t("fleetPage.tiles.quiet.label")}
                value={t("fleetPage.tiles.quiet.value")}
                hint={t("fleetPage.tiles.quiet.hint")}
                tip={t("fleetPage.tiles.quiet.tip")}
              />
            ) : (
              <>
                <Tile
                  label={t("fleetPage.tiles.errorRate.label")}
                  value={formatPercent(s.error_rate_24h)}
                  warn={s.error_rate_24h > ERROR_RATE_WARNING}
                  tip={t("fleetPage.tiles.errorRate.tip")}
                  hint={t("fleetPage.tiles.errorRate.hint", {
                    count: s.runs_24h,
                    failed: formatCount(s.failed_runs_24h),
                    runs: formatCount(s.runs_24h),
                  })}
                />
                <Tile
                  label={t("fleetPage.tiles.stuck.label")}
                  value={formatCount(s.stuck_runs_24h)}
                  warn={s.stuck_runs_24h > 0}
                  hint={t("fleetPage.tiles.stuck.hint", { count: s.orphans_reaped, orphans: formatCount(s.orphans_reaped) })}
                  tip={t("fleetPage.tiles.stuck.tip")}
                />
              </>
            )}
            <Tile
              label={t("fleetPage.tiles.meanDetect.label")}
              value={formatDuration(s.mean_detect_seconds)}
              hint={t("fleetPage.tiles.meanDetect.hint")}
              tip={t("fleetPage.tiles.meanDetect.tip")}
            />
          </div>

          <section className="section">
            <h2>
              {t("fleetPage.activeRuns.title")}
              <InfoTip topic={t("fleetPage.activeRuns.title")}>{t("fleetPage.activeRuns.intro")}</InfoTip>
            </h2>
            {s.active_runs.length === 0 ? (
              <Empty title={t("fleetPage.activeRuns.empty")} />
            ) : (
              <ul className="rows">
                {s.active_runs.map((r) => {
                  const purpose = purposeLabel(String(r.purpose));
                  return (
                    <li key={r.id}>
                      <Link to={runPath(r)} className="row row-link active-run">
                        <span className="run-row-main">
                          <span className="run-agent">@{r.agent_slug}</span>
                          <span className="muted">
                            {r.task_key ? t("fleetPage.activeRuns.purposeWithTask", { purpose, task: r.task_key }) : purpose}
                          </span>
                        </span>
                        <StatusBadge status={r.status} />
                        <span className="run-row-meta muted small">
                          <span className="mono">{r.model}</span>
                          <Money value={r.cost_usd} />
                          <RunDuration run={r} />
                        </span>
                      </Link>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>
        </>
      )}

      <section className="section">
        <h2>
          {t("fleetPage.registry.title")}
          <InfoTip topic={t("fleetPage.registry.title")}>{t("fleetPage.registry.intro")}</InfoTip>
        </h2>
        {agents.loading && <Loading />}
        {agents.error && <ErrorNote message={agents.error} onRetry={() => void agents.refetch()} />}
        {agents.data && list.length === 0 && <Empty title={t("fleetPage.registry.empty")} />}
        {list.length > 0 && (
          <ScrollX className="table-wrap" label={t("fleetPage.registry.title")}>
            <table className="table table-stack" role="table">
              <thead role="rowgroup">
                <tr role="row">
                  <th role="columnheader">{t("fleetPage.registry.columns.agent")}</th>
                  <Th wide tip={t("fleetPage.registry.columns.roleTip")}>{t("fleetPage.registry.columns.role")}</Th>
                  <Th wide tip={t("fleetPage.registry.columns.modelTip")}>{t("fleetPage.registry.columns.model")}</Th>
                  <Th tip={t("fleetPage.registry.columns.stageTip")}>{t("fleetPage.registry.columns.stage")}</Th>
                  <Th wide tip={t("fleetPage.registry.columns.approvedTip")}>{t("fleetPage.registry.columns.approved")}</Th>
                  <Th right wide tip={t("fleetPage.registry.columns.runsTip")}>
                    {t("fleetPage.registry.columns.runs")}
                  </Th>
                  <Th right wide tip={t("fleetPage.registry.columns.failedTip")}>
                    {t("fleetPage.registry.columns.failed")}
                  </Th>
                  <Th right tip={t("fleetPage.registry.columns.costTip")}>
                    {t("fleetPage.registry.columns.cost")}
                  </Th>
                  <th role="columnheader">
                    <span className="sr-only">{t("fleetPage.registry.columns.edit")}</span>
                  </th>
                </tr>
              </thead>
              <tbody role="rowgroup">
                {list.map((a) => (
                  <tr key={a.slug} role="row" className={a.stage === "retired" ? "row-dim" : undefined}>
                    <td role="cell" className="col-agent">
                      <Link to={`/fleet/agents/${encodeURIComponent(a.slug)}`} className="agent-link">
                        <span>@{a.slug}</span>
                        {a.name.toLowerCase() !== a.slug.replace(/-/g, " ") && (
                          <span className="muted small">{a.name}</span>
                        )}
                      </Link>
                    </td>
                    <td role="cell" className="col-wide">{t(`role.${a.role}`, { defaultValue: humanize(a.role) })}</td>
                    <td role="cell" className="mono small col-wide">
                      {a.model}
                      {a.role === "implementer" && a.planner_picks_model && (
                        <div className="field-hint">{t("fleetPage.registry.plannerPicks")}</div>
                      )}
                    </td>
                    <td role="cell" className="col-stage">
                      <StatusBadge status={a.stage} />
                      {a.review_due && (
                        <span className="tag tag-warning" title={t("fleetPage.registry.columns.reviewTip")}>
                          {t("reviewDue")}
                        </span>
                      )}
                    </td>
                    <td role="cell" className="col-wide">{a.approved ? t("yes") : <span className="tag tag-warning">{t("notApproved")}</span>}</td>
                    <td role="cell" className="right num col-wide">{formatCount(a.runs)}</td>
                    <td role="cell" className={`right num col-wide${a.failed_runs > 0 ? " text-danger" : ""}`}>{formatCount(a.failed_runs)}</td>
                    <td role="cell" className="right col-cost" data-label={t("fleetPage.registry.columns.cost")}>
                      <Money value={a.cost_usd} />
                    </td>
                    <td role="cell" className="col-edit">
                      {a.can_change && (
                        <Link
                          to={`/fleet/agents/${encodeURIComponent(a.slug)}?edit=1`}
                          className="icon-btn"
                          aria-label={t("fleetPage.registry.edit", { slug: a.slug })}
                          title={t("fleetPage.registry.edit", { slug: a.slug })}
                        >
                          <Icon name="edit" />
                        </Link>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollX>
        )}
      </section>
    </div>
  );
}

/** A column heading that explains itself on hover or focus. */
function Th({ tip, right = false, wide = false, children }: { tip: string; right?: boolean; wide?: boolean; children: ReactNode }) {
  const cls = [right && "right", wide && "col-wide"].filter(Boolean).join(" ");
  return (
    <th role="columnheader" className={cls || undefined}>
      <abbr title={tip} tabIndex={0} className="th-tip">
        {children}
      </abbr>
    </th>
  );
}

/**
 * One number of the dashboard. Its explanation shows when the tile is pointed
 * at, focused or tapped, and is read out with it.
 */
function Tile({
  label,
  value,
  hint,
  tip,
  warn = false,
  className,
}: {
  label: string;
  value: ReactNode;
  hint?: string;
  tip: string;
  warn?: boolean;
  className?: string;
}) {
  const { t } = useTranslation("fleet");
  const tipId = useId();
  const tile = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  // The explanation is wider than the tile; keep it on screen.
  const offset = useTipOffset(tile, open);

  return (
    <div
      ref={tile}
      className={["tile", warn && "tile-warn", className].filter(Boolean).join(" ")}
      tabIndex={0}
      aria-describedby={tipId}
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onFocus={() => setOpen(true)}
      onBlur={() => setOpen(false)}
      onKeyDown={(e) => e.key === "Escape" && setOpen(false)}
    >
      <div className="tile-label">
        {label}
        {warn && (
          <span className="tile-flag" aria-label={t("fleetPage.tileNeedsAttention")}>
            !
          </span>
        )}
      </div>
      <div className="tile-value num">{value}</div>
      {hint && <div className="tile-hint muted small">{hint}</div>}
      <div id={tipId} role="tooltip" className="tile-tip" style={{ left: offset }} hidden={!open}>
        {tip}
      </div>
    </div>
  );
}
