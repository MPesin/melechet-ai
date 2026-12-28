// Vite plugin that keeps the generated theme artefacts in step with theme/*.json:
// generates them before every build and dev start, regenerates when a theme file or the
// default locale's common.json changes in dev, and injects the theme-color tags and the
// app name into index.html.
import { join } from "node:path";
import { generateAll, loadTheme, themeColorTags, themeDir, webRoot } from "./generate.mjs";

export function theme() {
  const sources = [
    join(themeDir, "theme.json"),
    join(themeDir, "mark.json"),
    join(webRoot, "src", "i18n", "locales", "en", "common.json"),
  ];
  return {
    name: "melechet-theme",
    buildStart() {
      generateAll();
      for (const file of sources) this.addWatchFile(file);
    },
    configureServer(server) {
      server.watcher.add(sources);
      server.watcher.on("change", (file) => {
        if (sources.includes(file)) {
          generateAll();
          server.ws.send({ type: "full-reload" });
        }
      });
    },
    transformIndexHtml(html) {
      const { theme, app } = loadTheme();
      return {
        html: html.replaceAll("__APP_NAME__", app.name).replaceAll("__APP_DESCRIPTION__", app.description),
        tags: themeColorTags(theme),
      };
    },
  };
}
