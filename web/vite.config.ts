import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

// `npm run dev` proxies the daemon's network listener, which serves the API
// beside the built page; MUXSY_DAEMON names it when it is not the usual one.
const daemon = process.env.MUXSY_DAEMON ?? "http://127.0.0.1:7323";

export default defineConfig(({ mode }) => ({
  plugins: [react()],
  server: {
    // The daemon checks a WebSocket's Origin against its Host, which the
    // proxy must pass through unchanged.
    proxy: mode === "mock" ? undefined : { "/v1": { target: daemon, ws: true, changeOrigin: false } },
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
