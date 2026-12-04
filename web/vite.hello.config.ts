// Hello: the welcome before Care. The agent serves this build at /_seed/hello/ and /_seed/trust.
import react from "@vitejs/plugin-react";
import path from "node:path";
import { defineConfig } from "vite";

export default defineConfig({
  root: path.resolve(__dirname, "src/hello"),
  base: "/_seed/hello/",
  plugins: [react()],
  build: {
    outDir: path.resolve(__dirname, "../internal/webui/dist/hello"),
    emptyOutDir: true,
    target: "es2020",
    // Small SVGs (Care's logos) are inlined; the font files stay files.
    assetsInlineLimit: 8192,
  },
});
