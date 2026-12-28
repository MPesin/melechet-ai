import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { theme } from "./scripts/theme/vite-plugin.mjs";

// Dev only: forward API calls to a locally running orchestrator.
const apiTarget = process.env.API_PROXY ?? "http://localhost:8080";

export default defineConfig({
  plugins: [theme(), react()],
  build: { outDir: "dist", emptyOutDir: true },
  server: { proxy: { "/api": { target: apiTarget, changeOrigin: false } } },
});
