import type { RefObject } from "react";

/**
 * The input for a two-factor code: six digits from the authenticator app,
 * a recovery code, or either (Settings takes both in one field).
 */
export function CodeInput({
  kind,
  value,
  onChange,
  inputRef,
}: {
  kind: "app" | "recovery" | "either";
  value: string;
  onChange: (value: string) => void;
  inputRef: RefObject<HTMLInputElement | null>;
}) {
  const app = kind === "app";
  return (
    <input
      ref={inputRef}
      className={app ? "mono auth-code" : "mono"}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      inputMode={app ? "numeric" : "text"}
      autoComplete="one-time-code"
      autoCapitalize="off"
      autoCorrect="off"
      spellCheck={false}
      maxLength={app ? 8 : 32}
    />
  );
}
