import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react()],
  // Rotas desconhecidas devolvem 404, e assim o Wails atende /tiles em desenvolvimento.
  appType: "mpa",
  // O motor da janela no Linux (WebKitGTK) acompanha o Safari.
  build: { target: ["chrome110", "safari16.4"], emptyOutDir: true },
  test: { environment: "jsdom", setupFiles: "src/test/setup.ts" },
});
