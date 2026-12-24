import react from "@vitejs/plugin-react";
import { Config, Effect } from "effect";
import { defineConfig } from "vitest/config";

const sdk = new URL("./extensions/sdk.ts", import.meta.url).pathname;

const daemon = Config.String("MUXSY_DAEMON").pipe(Config.withDefault("http://127.0.0.1:7323"));

export default defineConfig(({ mode }) => ({
  plugins: [react(), mode === "unbundled" && {
    name: "omit-source-plugins",
    enforce: "pre",
    load(id) {
      if (id.endsWith("/plugins/bundled.ts")) {
        return "export default []";
      }

      if (/\/plugins\/(files|changes)\//.test(id)) {
        this.error("The unbundled client cannot import a source plugin: " + id);
      }

      return null;
    },
  }, {
    // The daemon builds plugins against these names (internal/webui/compile.go).
    name: "list-sdk-exports",
    generateBundle(_options, bundle) {
      const names = Object.values(bundle).flatMap((output) => output.type === "chunk" ? output.modules[sdk]?.renderedExports ?? [] : []);

      if (!names.length) {
        this.error("The build does not contain the plugin SDK");
      }

      this.emitFile({ type: "asset", fileName: "sdk-exports.json", source: JSON.stringify(names.toSorted()) });
    },
  }],
  resolve: { alias: { "@muxsy/sdk": sdk }, dedupe: ["effect"] },
  server: {
    // The daemon checks a WebSocket's Origin against its Host, which the
    // proxy must pass through unchanged.
    proxy: mode === "mock" ? undefined : {
      "/v1": { target: Effect.runSync(daemon), ws: true, changeOrigin: false },
      "/_plugins/": { target: Effect.runSync(daemon) },
      "/widget-frame.html": { target: Effect.runSync(daemon) },
    },
  },
  build: {
    outDir: mode === "unbundled" ? "../internal/webui/unbundled" : "../internal/webui/dist",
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
