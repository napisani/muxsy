import react from "@vitejs/plugin-react";
import { Config, Effect } from "effect";
import { defineConfig } from "vitest/config";

const daemon = Config.String("MUXSY_DAEMON").pipe(Config.withDefault("http://127.0.0.1:7323"));

export default defineConfig(({ mode }) => ({
  plugins: [react()],
  resolve: { dedupe: ["effect"] },
  server: {
    // The daemon checks a WebSocket's Origin against its Host, which the
    // proxy must pass through unchanged.
    proxy: mode === "mock" ? undefined : { "/v1": { target: Effect.runSync(daemon), ws: true, changeOrigin: false } },
  },
  build: {
    outDir: "../internal/webui/dist",
    emptyOutDir: true,
  },
  test: {
    include: ["**/*.test.{ts,tsx}"],
    exclude: ["node_modules/**", "tools/**"],
    environment: "happy-dom",
    // The client builds its WebSocket address from the page's own.
    environmentOptions: { happyDOM: { url: "http://muxsy.test/" } },
    setupFiles: ["./test-setup.ts"],
  },
}));
