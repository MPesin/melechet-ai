// Typed access to the colour-scheme choice that public/color-scheme.js keeps and applies.
import { useSyncExternalStore } from "react";

export type ColorScheme = "auto" | "light" | "dark";

/** The order the toggle cycles through. */
export const COLOR_SCHEMES: readonly ColorScheme[] = ["auto", "light", "dark"];

declare global {
  interface Window {
    colorScheme?: { get(): ColorScheme; set(pref: ColorScheme): void; EVENT: string };
  }
}

function subscribe(onChange: () => void) {
  const event = window.colorScheme?.EVENT;
  if (!event) return () => {};
  window.addEventListener(event, onChange);
  return () => window.removeEventListener(event, onChange);
}

const get = (): ColorScheme => window.colorScheme?.get() ?? "auto";

export function setColorScheme(pref: ColorScheme) {
  window.colorScheme?.set(pref);
}

/** The current choice; re-renders when it changes here or in another tab. */
export function useColorScheme(): ColorScheme {
  return useSyncExternalStore(subscribe, get, () => "auto");
}
