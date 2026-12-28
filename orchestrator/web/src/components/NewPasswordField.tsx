import type { RefObject } from "react";
import { withoutSpaces } from "../lib/password";
import { PasswordRules } from "./PasswordRules";
import { Field } from "./ui";

/**
 * The field for choosing a password, with the server's rule ticked off below
 * it. Whitespace is dropped as it is typed or pasted.
 */
export function NewPasswordField({
  label,
  value,
  onChange,
  inputRef,
  id,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  inputRef: RefObject<HTMLInputElement | null>;
  id: string;
}) {
  return (
    <>
      <Field label={label}>
        <input
          ref={inputRef}
          type="password"
          value={value}
          onChange={(e) => onChange(withoutSpaces(e.target.value))}
          autoComplete="new-password"
          aria-describedby={id}
        />
      </Field>
      <PasswordRules password={value} id={id} />
    </>
  );
}
