import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import { api } from "../api/client";
import type { UsageSlice } from "../api/types";
import { ScrollX } from "../components/ScrollX";
import { ErrorNote, InfoTip, Loading } from "../components/ui";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useDebounced } from "../hooks/util";
import { formatBudget, formatCount, formatUSD, formatDayKey } from "../lib/format";

const EMPTY: UsageSlice = { key: "", label: "", calls: 0, input_tokens: 0, output_tokens: 0, cost_usd: 0 };

/** What the platform spent on model calls, and where. */
export function UsagePage() {
  const { t } = useTranslation("usage");
  const q = useQuery(() => api.getUsage(), []);
  const refresh = useDebounced(() => void q.refetch(), 1500);
  useStream(
    {},
    {
      onEvent: (ev) => {
        if (ev.kind === "activity" && ev.activity === "run") refresh();
      },
      onReconnect: refresh,
    },
  );

  const u = q.data;
  const total = (key: string) => u?.totals.find((t) => t.key === key) ?? EMPTY;
  const all = total("all");
  const paid = (key: string) => u?.paid_by_you.find((t) => t.key === key) ?? EMPTY;
  const calls = (n: number) => t("calls", { count: n, calls: formatCount(n) });

  return (
    <div className="page">
      <div className="page-head">
        <h1>
          {t("title")}
          <InfoTip topic={t("title")}>{t("intro")}</InfoTip>
        </h1>
      </div>

      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}

      {u && (
        <>
          <div className="tiles">
            <Tile label={t("tiles.today")} value={formatUSD(total("today").cost_usd)} hint={calls(total("today").calls)} />
            <Tile label={t("tiles.month")} value={formatUSD(total("month").cost_usd)} hint={calls(total("month").calls)} />
            <Tile label={t("tiles.allTime")} value={formatUSD(all.cost_usd)} hint={calls(all.calls)} />
            <Tile label={t("tiles.inputTokens")} value={formatCount(all.input_tokens)} hint={t("tiles.inputTokensHint")} />
            <Tile label={t("tiles.outputTokens")} value={formatCount(all.output_tokens)} hint={t("tiles.outputTokensHint")} />
          </div>

          <p className="muted section-hint">
            {t("paidByYou", {
              today: formatUSD(paid("today").cost_usd),
              month: formatUSD(paid("month").cost_usd),
              all: formatUSD(paid("all").cost_usd),
            })}
          </p>

          <section className="section">
            <h2>{t("daily.title")}</h2>
            <p className="muted section-hint">{t("daily.hint")}</p>
            <DailyChart days={u.by_day} />
          </section>

          <Breakdown
            title={t("breakdown.byProject")}
            rows={u.by_project}
            name={(r) => <Link to={`/projects/${r.key}`}>{r.label}</Link>}
            extra={{
              head: t("breakdown.budget"),
              cell: (r) =>
                r.budget_usd
                  ? t("breakdown.budgetUsed", {
                      budget: formatUSD(r.budget_usd),
                      percent: Math.round((r.cost_usd / r.budget_usd) * 100),
                    })
                  : t("breakdown.noBudget"),
            }}
          />
          <Breakdown
            title={t("breakdown.byAgent")}
            rows={u.by_agent}
            name={(r) => <Link to={`/fleet/agents/${r.key}`}>@{r.label}</Link>}
          />
          <Breakdown title={t("breakdown.byModel")} rows={u.by_model} name={(r) => <span className="mono">{r.label}</span>} />
        </>
      )}
    </div>
  );
}

function Tile({ label, value, hint }: { label: string; value: string; hint: string }) {
  return (
    <div className="tile">
      <div className="tile-label">{label}</div>
      <div className="tile-value num">{value}</div>
      <div className="tile-hint muted small">{hint}</div>
    </div>
  );
}

const dayLabel = formatDayKey;

/** A round number at or above the largest value, for the top of the axis. */
function niceMax(v: number): number {
  if (v <= 0) return 1;
  const pow = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * pow >= v) return m * pow;
  return 10 * pow;
}

/** Bars apart that the two amount labels are kept at the least. */
const LABEL_GAP = 4;

/** Width in pixels of an amount label ("$12.40") in the chart, near enough: it is set in the smallest size, bold. */
const labelWidth = (text: string) => text.length * 7.5 + 2;

/** One series (spend), one bar per day: the title names it, so no legend. */
function DailyChart({ days }: { days: UsageSlice[] }) {
  const { t } = useTranslation("usage");
  const [hover, setHover] = useState<number>();
  const [table, setTable] = useState(false);
  const max = niceMax(Math.max(...days.map((d) => d.cost_usd), 0));
  const shown = hover === undefined ? undefined : days[hover];
  // The highest day and today carry their figure, so the chart reads without
  // hovering; the others show theirs on hover or focus. Today's is left out
  // when it is close enough to the peak for the two to collide.
  const peak = days.reduce((best, d, i) => (d.cost_usd > days[best]!.cost_usd ? i : best), 0);
  const today = days.length - 1;
  // A label is wider than a bar, and on a phone than several. Today's label
  // ends at the chart's right edge, so it lies over the last `over` bars: it
  // sits above the tallest of them rather than across it, and is left out when
  // the peak's label would be in its way.
  const bars = useRef<HTMLDivElement>(null);
  const [barWidth, setBarWidth] = useState(0);
  const nothingSpent = days.every((d) => d.cost_usd === 0);
  useEffect(() => {
    const el = bars.current;
    if (!el) return;
    const measure = () => setBarWidth(el.clientWidth / days.length);
    measure();
    const sizes = new ResizeObserver(measure);
    sizes.observe(el);
    return () => sizes.disconnect();
  }, [days.length, table, nothingSpent]);
  const over = barWidth > 0 ? Math.ceil(labelWidth(formatUSD(days[today]?.cost_usd)) / barWidth) : 1;
  const todayClear = Math.max(...days.slice(-over).map((d) => d.cost_usd), 0);
  const labelled = new Set(today - peak >= Math.max(LABEL_GAP, over + Math.ceil(over / 2)) ? [peak, today] : [peak]);

  if (nothingSpent) {
    return <p className="muted">{t("daily.nothingSpent")}</p>;
  }
  return (
    <div className="card usage-chart">
      <div className="usage-chart-head">
        <div className="usage-readout" aria-live="polite">
          {shown ? (
            <>
              <strong className="num">{formatUSD(shown.cost_usd)}</strong>
              <span className="muted small">
                {t("daily.readout", { count: shown.calls, day: dayLabel(shown.key, true), calls: formatCount(shown.calls) })}
              </span>
            </>
          ) : (
            <span className="muted small">{t("daily.readoutHint")}</span>
          )}
        </div>
        <button type="button" className="btn btn-small" aria-pressed={table} onClick={() => setTable((v) => !v)}>
          {table ? t("daily.showChart") : t("daily.showTable")}
        </button>
      </div>
      {table ? (
        <table className="usage-table">
          <thead>
            <tr>
              <th scope="col">{t("daily.day")}</th>
              <th scope="col" className="num-col">
                {t("daily.spend")}
              </th>
              <th scope="col" className="num-col">
                {t("daily.calls")}
              </th>
            </tr>
          </thead>
          <tbody>
            {[...days].reverse().map((d) => (
              <tr key={d.key}>
                <th scope="row">{dayLabel(d.key, true)}</th>
                <td className="num-col num">{formatUSD(d.cost_usd)}</td>
                <td className="num-col num">{formatCount(d.calls)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <div className="usage-plot">
          <div className="usage-axis muted small" aria-hidden="true">
            <span>{formatUSD(max)}</span>
            <span>{formatUSD(max / 2)}</span>
            <span>{formatBudget(0)}</span>
          </div>
          <div
            ref={bars}
            className="usage-bars"
            role="list"
            aria-label={t("daily.barsLabel")}
            onMouseLeave={() => setHover(undefined)}
          >
            {days.map((d, i) => (
              <button
                key={d.key}
                type="button"
                role="listitem"
                className={`usage-bar${hover === i ? " usage-bar-on" : ""}`}
                aria-label={t("daily.bar", { count: d.calls, day: dayLabel(d.key, true), spend: formatUSD(d.cost_usd) })}
                onMouseEnter={() => setHover(i)}
                onClick={() => setHover(i)}
                onFocus={() => setHover(i)}
                onBlur={() => setHover(undefined)}
              >
                <span style={{ height: `${(d.cost_usd / max) * 100}%` }} />
                {labelled.has(i) && d.cost_usd > 0 && (
                  <em
                    className="usage-bar-label num"
                    aria-hidden="true"
                    style={{ bottom: `${((i === today && i !== peak ? todayClear : d.cost_usd) / max) * 100}%` }}
                  >
                    {formatUSD(d.cost_usd)}
                  </em>
                )}
              </button>
            ))}
          </div>
          <div className="usage-dates muted small" aria-hidden="true">
            <span>{dayLabel(days[0]!.key)}</span>
            <span>{dayLabel(days[Math.floor(days.length / 2)]!.key)}</span>
            <span>{t("daily.today")}</span>
          </div>
        </div>
      )}
    </div>
  );
}

function Breakdown({
  title,
  rows,
  name,
  extra,
}: {
  title: string;
  rows: UsageSlice[];
  name: (r: UsageSlice) => ReactNode;
  extra?: { head: string; cell: (r: UsageSlice) => string };
}) {
  const { t } = useTranslation("usage");
  const max = Math.max(...rows.map((r) => r.cost_usd), 0);
  return (
    <section className="section">
      <h2>{title}</h2>
      {rows.length === 0 ? (
        <p className="muted">{t("breakdown.empty")}</p>
      ) : (
        <ScrollX className="card usage-table-wrap" label={title}>
          <table className="usage-table usage-breakdown">
            <thead>
              <tr>
                <th scope="col">{t("breakdown.name")}</th>
                <th scope="col" className="num-col">
                  {t("breakdown.spend")}
                </th>
                <th scope="col" className="usage-share" aria-hidden="true" />
                <th scope="col" className="num-col">
                  {t("breakdown.calls")}
                </th>
                <th scope="col" className="num-col">
                  {t("breakdown.inputTokens")}
                </th>
                <th scope="col" className="num-col">
                  {t("breakdown.outputTokens")}
                </th>
                {extra && <th scope="col">{extra.head}</th>}
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.key}>
                  <th scope="row">{name(r)}</th>
                  <td className="num-col num">{formatUSD(r.cost_usd)}</td>
                  <td className="usage-share" aria-hidden="true">
                    <span className="usage-share-bar" style={{ width: max > 0 ? `${(r.cost_usd / max) * 100}%` : 0 }} />
                  </td>
                  <td className="num-col num">{formatCount(r.calls)}</td>
                  <td className="num-col num">{formatCount(r.input_tokens)}</td>
                  <td className="num-col num">{formatCount(r.output_tokens)}</td>
                  {extra && <td>{extra.cell(r)}</td>}
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      )}
    </section>
  );
}
