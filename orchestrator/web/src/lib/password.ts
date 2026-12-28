import { useEffect, useState } from "react";
import { auth } from "../api/client";
import type { PasswordNeed, PasswordPolicy } from "../api/types";
import { passwordNeedsText } from "./passwordText";

/**
 * The password rule comes from the server (GET /auth/options): which rules,
 * in which order, and the lengths. Fetched once per page load.
 */
let policyPromise: Promise<PasswordPolicy> | undefined;

export function usePasswordPolicy(): PasswordPolicy | undefined {
  const [policy, setPolicy] = useState<PasswordPolicy>();
  useEffect(() => {
    let live = true;
    policyPromise ??= auth.options().then((o) => o.password);
    policyPromise.then(
      (p) => live && setPolicy(p),
      () => {
        policyPromise = undefined; // try again next time; the server still checks
      },
    );
    return () => {
      live = false;
    };
  }, []);
  return policy;
}

/** Whitespace as the server's unicode.IsSpace sees it. */
const SPACE_CLASS = "[\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]";
const SPACE = new RegExp(SPACE_CLASS, "u");
const SPACES = new RegExp(SPACE_CLASS, "gu");

/** A new password never holds whitespace: typing or pasting it does nothing. */
export function withoutSpaces(value: string): string {
  return value.replace(SPACES, "");
}

/** How each rule the server names is met, to tick it off while typing. */
const MET: Record<PasswordNeed, (pw: string, policy: PasswordPolicy) => boolean> = {
  length: (pw, p) => [...pw].length >= p.min_length,
  upper: (pw) => /\p{Lu}/u.test(pw),
  lower: (pw) => /\p{Ll}/u.test(pw),
  digit: (pw) => /\p{Nd}/u.test(pw),
  // Anything but a letter or a digit; a letter with no case, as in Hebrew, is neither.
  symbol: (pw) => /[^\p{L}\p{Nd}]/u.test(withoutSpaces(pw)),
  spaces: (pw) => !SPACE.test(pw),
  too_long: (pw, p) => new TextEncoder().encode(pw).length <= p.max_bytes,
};

/** What a new password lacks under the server's rule; none until the rule is known. */
export function passwordNeeds(pw: string, policy: PasswordPolicy | undefined): PasswordNeed[] {
  if (!policy) return [];
  for (const n of ["too_long", "spaces"] as const) if (!MET[n](pw, policy)) return [n];
  return policy.rules.filter((rule) => !MET[rule](pw, policy));
}

/** The sentence that says what a new password still needs, or undefined when it is fine. */
export function usePasswordProblem(pw: string): string | undefined {
  const policy = usePasswordPolicy();
  const needs = passwordNeeds(pw, policy);
  return needs.length ? passwordNeedsText(needs, policy) : undefined;
}
