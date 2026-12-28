import { useTranslation } from "react-i18next";
import type { TicketStatus, TicketStep } from "../../api/types";
import { statusLabel } from "../../lib/tickets";
import { Icon, type IconName } from "../icons";

// Every TicketStatus has a label and a "failed at" phrase in the locale files: tsc checks
// the keys, so a status added to the API fails the type check until it is translated.

const MARKS: Partial<Record<TicketStep["state"], IconName>> = { past: "check", failed: "alert" };

/**
 * The ticket flow. The server lays out the steps and says where the ticket
 * is, including the step a failed ticket stopped at. The server does not
 * record where a cancelled ticket stopped (every step comes back "todo"), and
 * a row of empty dots would only suggest it never started, so a cancelled
 * ticket shows no row; the overview's "cancelled" note says what happened.
 */
export function Stepper({ steps, status }: { steps: TicketStep[]; status: TicketStatus }) {
  const { t } = useTranslation("tickets");
  if (status === "cancelled") return null;
  return (
    <ol className="stepper" aria-label={t("stepper.label")}>
      {steps.map((step) => {
        const cls = [
          "step",
          `step-${step.state}`,
          step.gate ? "step-gate" : "",
          step.optional ? "step-optional" : "",
        ]
          .filter(Boolean)
          .join(" ");
        const here = step.state === "current" || step.state === "failed";
        const mark = MARKS[step.state];
        return (
          <li key={step.status} className={cls} aria-current={here ? "step" : undefined}>
            <span className="step-mark" aria-hidden="true">
              {mark && <Icon name={mark} size={12} />}
            </span>
            <span className="step-label">
              {step.state === "failed"
                ? t(`stepper.failedAt.${step.status}`)
                : statusLabel(step.status)}
              {step.optional && step.state !== "failed" && <span className="step-note"> {t("stepper.ifNeeded")}</span>}
            </span>
          </li>
        );
      })}
    </ol>
  );
}
