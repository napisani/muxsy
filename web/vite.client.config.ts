import { defineConfig } from "vite";

export default defineConfig({
  publicDir: false,
  build: {
    outDir: "../dist/web-client",
    emptyOutDir: false,
    lib: {
      entry: "api/client.ts",
      formats: ["es"],
      fileName: () => "muxsy-client.js",
    },
  },
});
