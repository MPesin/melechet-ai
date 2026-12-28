// Localisation. All user-facing text comes from ./locales/<language>/<namespace>.json
// through t() (useTranslation in components, i18n.t elsewhere); numbers and dates are
// formatted with locale() through Intl, in lib/format.ts.
//
// Only English exists today. When a second language is added, the user's choice is a
// per-user setting: store it in the API (like other per-user state) and apply it with
// i18n.changeLanguage, so web and mobile agree. Do not keep it in localStorage.
import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import { namespaces, resources } from "./resources";

export const DEFAULT_LOCALE = "en";
export const SUPPORTED_LOCALES = ["en"] as const;

void i18n.use(initReactI18next).init({
  resources,
  lng: DEFAULT_LOCALE,
  fallbackLng: DEFAULT_LOCALE,
  supportedLngs: SUPPORTED_LOCALES,
  ns: namespaces,
  defaultNS: "common",
  interpolation: { escapeValue: false }, // React escapes already
  initAsync: false,
});

/** The active language, for Intl formatters. */
export function locale(): string {
  return i18n.resolvedLanguage ?? DEFAULT_LOCALE;
}

// <html lang> and <html dir> follow the language, so screen readers and right-to-left
// languages work without per-page code.
function applyToDocument(lng: string) {
  document.documentElement.lang = lng;
  document.documentElement.dir = i18n.dir(lng);
}
applyToDocument(locale());
i18n.on("languageChanged", applyToDocument);

export default i18n;
