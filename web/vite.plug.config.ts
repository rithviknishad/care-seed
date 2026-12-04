// The care_seed_fe plug: the Setup Assistant and "This box", inside Care. Care loads it from
// REACT_ENABLED_APPS=seed/care_seed_fe@/_seed/plug/assets/remoteEntry.js (the agent serves this build).
import federation from "@originjs/vite-plugin-federation";
import react from "@vitejs/plugin-react";
import path from "node:path";
import { defineConfig } from "vite";

import { scopeCss } from "./scripts/scope-css";

export default defineConfig({
  // No base: the federation plugin then names chunks "./<chunk>", which the browser resolves
  // against remoteEntry.js (the same note as ohcnetwork's care_*_fe plugs).
  plugins: [
    federation({
      name: "care_seed_fe",
      filename: "remoteEntry.js",
      exposes: { "./manifest": "./src/plug/manifest.tsx" },
      // Libraries care_fe owns: one React, and the host's router (care_fe vite.config.mts).
      shared: ["react", "react-dom", "@tanstack/react-router"],
    }),
    react(),
    scopeCss(".care-seed"),
  ],
  build: {
    outDir: path.resolve(__dirname, "../internal/webui/dist/plug"),
    emptyOutDir: true,
    target: "es2022",
    cssCodeSplit: false,
    modulePreload: false,
    rollupOptions: { input: { main: "./src/plug/index.ts" }, output: { format: "esm" } },
  },
});
