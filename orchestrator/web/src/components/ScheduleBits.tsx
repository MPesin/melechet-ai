import type { CSSProperties } from "react";
import { Trans, useTranslation } from "react-i18next";
import { Link } from "react-router-dom";
import type { Schedule, ScheduleRun } from "../api/types";
import { agentHue, formatBudget, formatUSD } from "../lib/format";
import { runOutcome, scheduleState } from "../lib/schedules";
import { useProjectScope } from "./ProjectScope";
import { Badge } from "./ui";

/** An agent's @name with its colour dot, as everywhere else in the app. */
export function AgentName({ slug, link = false }: { slug: string; link?: boolean }) {
  const { agents } = useProjectScope();
  const style = { "--agent-hue": agentHue(slug, agents.map((a) => a.slug)) } as CSSProperties;
  return link ? (
    <Link to={`/fleet/agents/${slug}`} className="agent-name" style={style}>
      @{slug}
    </Link>
  ) : (
    <span className="agent-name" style={style}>
      @{slug}
    </span>
  );
}

export function ScheduleStateBadge({ state }: { state: Schedule["state"] }) {
  return <Badge {...scheduleState(state)} />;
}

export function RunOutcomeBadge({ status, step }: { status: ScheduleRun["status"]; step?: ScheduleRun["step"] }) {
  return <Badge {...runOutcome(status, step)} />;
}

/** Who a schedule's starts go to, in words. */
export function ScheduleHandler({ schedule: s }: { schedule: Pick<Schedule, "kind" | "agent"> }) {
  const { t } = useTranslation("schedules");
  if (s.kind === "reminder" || !s.agent) return <span className="muted">{t("bits.noAgent")}</span>;
  return <AgentName slug={s.agent} link />;
}

/** The agents that handled one start, or "Nobody". */
export function RunAgents({ agents }: { agents: readonly string[] }) {
  const { t } = useTranslation("schedules");
  if (agents.length === 0) return <span className="muted">{t("bits.nobody")}</span>;
  return (
    <>
      {agents.map((slug, i) => (
        <span key={slug}>
          {i > 0 && t("listSeparator")}
          <AgentName slug={slug} />
        </span>
      ))}
    </>
  );
}

/** "$9.84 of $25" for a schedule's month, or "Free" for reminders. */
export function MonthSpend({ schedule: s }: { schedule: Pick<Schedule, "kind" | "spent_month_usd" | "monthly_usd"> }) {
  const { t } = useTranslation("schedules");
  if (s.kind === "reminder") return <span className="muted">{t("bits.free")}</span>;
  return (
    <span className="num">
      {s.monthly_usd ? (
        <Trans
          t={t}
          i18nKey="bits.monthSpendOf"
          values={{ spent: formatUSD(s.spent_month_usd), budget: formatBudget(s.monthly_usd) }}
          components={{ muted: <span className="muted" /> }}
        />
      ) : (
        formatUSD(s.spent_month_usd)
      )}
    </span>
  );
}
