import { readFileSync } from "node:fs";
import { defineConfig } from "vite";

export default defineConfig(({ mode }) => ({
  publicDir: false,
  build: {
    outDir: "../dist/web-client",
    emptyOutDir: false,
    lib: {
      entry: mode === "board" ? "examples/sessionBoard.ts" : "api/client.ts",
      formats: ["es"],
      fileName: () => mode === "board" ? "board.js" : "muxsy-client.js",
    },
    rolldownOptions: {
      output: { banner: `/*!\n${readFileSync(new URL("./public/licenses/effect.txt", import.meta.url), "utf8")}*/` },
    },
  },
}));
