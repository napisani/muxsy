import { createBundledHighlighter, makeSingletonHighlighter, type ThemedToken } from "shiki/core";
import { createJavaScriptRegexEngine } from "shiki/engine/javascript";
import type { DiffSide } from "../../components/Annotations/annotation.ts";
import type { Line } from "./changeModel.ts";

const languages = {
  bash: () => import("shiki/langs/bash.mjs"),
  css: () => import("shiki/langs/css.mjs"),
  dockerfile: () => import("shiki/langs/dockerfile.mjs"),
  go: () => import("shiki/langs/go.mjs"),
  html: () => import("shiki/langs/html.mjs"),
  javascript: () => import("shiki/langs/javascript.mjs"),
  json: () => import("shiki/langs/json.mjs"),
  jsonc: () => import("shiki/langs/jsonc.mjs"),
  jsx: () => import("shiki/langs/jsx.mjs"),
  lua: () => import("shiki/langs/lua.mjs"),
  markdown: () => import("shiki/langs/markdown.mjs"),
  nix: () => import("shiki/langs/nix.mjs"),
  python: () => import("shiki/langs/python.mjs"),
  rust: () => import("shiki/langs/rust.mjs"),
  toml: () => import("shiki/langs/toml.mjs"),
  tsx: () => import("shiki/langs/tsx.mjs"),
  typescript: () => import("shiki/langs/typescript.mjs"),
  yaml: () => import("shiki/langs/yaml.mjs"),
  zig: () => import("shiki/langs/zig.mjs"),
};
type Language = keyof typeof languages;
const extensions = new Map<string, Language>([
  [".bash", "bash"], [".cjs", "javascript"], [".css", "css"], [".dockerfile", "dockerfile"],
  [".go", "go"], [".html", "html"], [".js", "javascript"], [".json", "json"], [".jsonc", "jsonc"],
  [".jsx", "jsx"], [".lua", "lua"], [".md", "markdown"], [".mjs", "javascript"], [".mts", "typescript"],
  [".nix", "nix"], [".py", "python"], [".rs", "rust"], [".sh", "bash"], [".toml", "toml"],
  [".ts", "typescript"], [".tsx", "tsx"], [".yaml", "yaml"], [".yml", "yaml"], [".zig", "zig"],
]);

const theme = "kanagawa-dragon";
const getHighlighter = makeSingletonHighlighter(createBundledHighlighter({
  langs: languages,
  themes: { [theme]: () => import("shiki/themes/kanagawa-dragon.mjs") },
  // The bundled UI's content security policy disallows WebAssembly compilation.
  engine: () => createJavaScriptRegexEngine({ forgiving: true }),
}));

export type PatchSyntax = Record<DiffSide, ReadonlyMap<Line, readonly ThemedToken[]>>;

export async function highlightPatch(path: string, hunks: readonly { lines: readonly Line[] }[]): Promise<PatchSyntax | undefined> {
  const name = path.toLowerCase().split("/").at(-1) ?? "";
  const lang = name === "dockerfile" ? "dockerfile" : extensions.get(name.slice(Math.max(0, name.lastIndexOf("."))));
  // Generated patches can be expensive even when they fit the row limit.
  const size = hunks.reduce((total, hunk) => hunk.lines.reduce((sum, line) => sum + line.text.length, total), 0);
  if (!lang || !size || size > 200_000) {
    return undefined;
  }
  const highlighter = await getHighlighter({ langs: [lang], themes: [theme] });
  const before = new Map<Line, readonly ThemedToken[]>();
  const after = new Map<Line, readonly ThemedToken[]>();

  function color(lines: readonly Line[], side: DiffSide, result: Map<Line, readonly ThemedToken[]>) {
    const source = lines.filter((line) => (side === "HEAD" ? line.before : line.after) !== undefined);
    const tokens = highlighter.codeToTokensBase(source.map((line) => line.text).join("\n"), {
      lang, theme, tokenizeMaxLineLength: 2000, tokenizeTimeLimit: 15,
    });
    for (const [index, line] of source.entries()) {
      const row = tokens[index];
      if (row?.map((token) => token.content).join("") === line.text) {
        result.set(line, row);
      }
    }
  }

  // A hunk cannot inherit lexical state across lines that the patch omits.
  for (const hunk of hunks) {
    color(hunk.lines, "HEAD", before);
    color(hunk.lines, "worktree", after);
  }
  return { HEAD: before, worktree: after };
}
