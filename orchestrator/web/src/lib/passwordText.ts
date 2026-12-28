import i18n from "../i18n";
import type { PasswordNeed, PasswordPolicy } from "../api/types";
import { formatList } from "./format";

/**
 * What a password lacks, in the active language. The codes are the server's
 * (Error.password_needs, secure.PasswordNeeds), so the server's refusal and the
 * form's own check read the same.
 */
export function passwordNeedsText(needs: readonly PasswordNeed[], policy?: Pick<PasswordPolicy, "min_length" | "max_bytes">): string {
  if (needs.includes("too_long")) return i18n.t("common:password.tooLong", { max: policy?.max_bytes ?? 256 });
  if (needs.includes("spaces")) return i18n.t("common:password.spaces");
  const min = policy?.min_length ?? 10;
  const words = needs.map((n) => i18n.t(`common:password.${n as "length" | "upper" | "lower" | "digit" | "symbol"}`, { min }));
  return i18n.t("common:password.needs", { what: formatList(words) });
}
