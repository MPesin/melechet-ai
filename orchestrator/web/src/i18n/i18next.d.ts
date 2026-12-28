// Types every t() key against the English files, so a missing or misspelt key fails the
// type check instead of showing the key on screen.
import "i18next";
import type { en } from "./resources";

declare module "i18next" {
  interface CustomTypeOptions {
    defaultNS: "common";
    resources: typeof en;
  }
}
