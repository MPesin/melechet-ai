import { useTranslation } from "react-i18next";
import { passwordNeeds, usePasswordPolicy } from "../lib/password";
import { Icon } from "./icons";

/**
 * What a new password must hold, under its field, each rule ticked off while
 * the person types. The rule is the server's (GET /auth/options).
 */
export function PasswordRules({ password, id }: { password: string; id?: string }) {
  const { t } = useTranslation("common");
  const policy = usePasswordPolicy();
  if (!policy) return null;
  const needs = new Set(passwordNeeds(password, policy));
  return (
    <div className="password-rules" id={id}>
      <span className="field-hint">{t("password.intro")}</span>
      <ul>
        {policy.rules.map((rule) => {
          const met = !needs.has(rule);
          return (
            <li key={rule} className={met ? "met" : undefined}>
              <Icon name={met ? "check" : "close"} size={12} />
              <span>{t(`password.rule.${rule as "length" | "upper" | "lower" | "digit" | "symbol"}`, { min: policy.min_length })}</span>
              <span className="sr-only">{met ? t("password.met") : t("password.notMet")}</span>
            </li>
          );
        })}
      </ul>
      <span className="field-hint">{t("password.noSpacesHint")}</span>
    </div>
  );
}
