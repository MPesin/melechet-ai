// Every locale's translations, one JSON file per namespace (a part of the app).
// To add a language: copy locales/en/ to locales/<code>/, translate the values, add it
// here and to SUPPORTED_LOCALES in ./index.ts. English is the source and the fallback.
import admin from "./locales/en/admin.json";
import auth from "./locales/en/auth.json";
import common from "./locales/en/common.json";
import fleet from "./locales/en/fleet.json";
import projects from "./locales/en/projects.json";
import schedules from "./locales/en/schedules.json";
import settings from "./locales/en/settings.json";
import sharing from "./locales/en/sharing.json";
import tickets from "./locales/en/tickets.json";
import tutorials from "./locales/en/tutorials.json";
import usage from "./locales/en/usage.json";

export const en = { admin, auth, common, fleet, projects, schedules, settings, sharing, tickets, tutorials, usage };

export const resources = { en };

export type Namespace = keyof typeof en;
export const namespaces = Object.keys(en) as Namespace[];
