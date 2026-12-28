import { expect, it } from "bun:test";
import kinds from "../../../internal/vcs/testdata/filekinds.json";
import {
  describeFile,
  emptyFilters,
  fileKind,
  matchingFiles,
} from "./changeModel.ts";

it("classifies the same paths as worktree search", () => {
  for (const [path, expected] of Object.entries(kinds)) {
    expect<string>(fileKind(path), path).toBe(expected);
  }
});

const main = describeFile({
  path: "src/form.ts",
  status: "modified",
  patch:
    "@@ -8,2 +8,2 @@\n const context = 0;\n-return oldTarget;\n+return target;\n",
});

const test = describeFile({
  path: "src/form.test.ts",
  status: "untracked",
  patch: "@@ -0,0 +1 @@\n+expect(targetName).toBeDefined();\n",
});

const docs = describeFile({
  path: "docs/guide.md",
  status: "deleted",
  patch: "@@ -1 +0,0 @@\n-Use the form.\n",
});

const files = [main, test, docs];

it("keeps old and new line positions and does not treat file headers as changes", () => {
  const file = describeFile({
    path: "link",
    status: "modified",
    patch:
      "@@ -1 +0,0 @@\n-old text\nnew file mode 120000\n--- /dev/null\n+++ b/link\n@@ -0,0 +1 @@\n+target\n\\ No newline at end of file\n",
  });

  expect([file.adds, file.deletes]).toEqual([1, 1]);
  expect(file.hunks[1]?.lines).toEqual([
    { kind: "added", after: 1, text: "target" },
    { kind: "note", text: "No newline at end of file" },
  ]);
});

it("intersects path, change kind and token filters without matching a larger identifier or unchanged lines", () => {
  const filter = (changes = emptyFilters) =>
    matchingFiles(files, changes, new Map()).map((file) => file.path);

  expect(filter({ ...emptyFilters, globs: "*.md, **/*.test.ts" })).toEqual([
    test.path,
    docs.path,
  ]);
  expect(
    filter({
      ...emptyFilters,
      globs: "src",
      token: "target",
      changes: ["Modified"],
    }),
  ).toEqual([main.path]);
  expect(filter({ ...emptyFilters, token: "context" })).toEqual([]);
  expect(filter({ ...emptyFilters, token: "oldTarget" })).toEqual([main.path]);
});

it("normalizes directory globs, matches bracket classes and rejects malformed input", () => {
  const byGlob = (globs: string) =>
    matchingFiles(files, { ...emptyFilters, globs }, new Map());

  expect(byGlob("src/")).toEqual([main, test]);
  expect(byGlob("./src")).toEqual([main, test]);
  expect(byGlob("src/[!x]orm.ts")).toEqual([main]);
  expect(byGlob("src/[q-z]orm.ts")).toEqual([]);
  expect(byGlob("docs, src/[")).toEqual([]);
});

it("only hides files that are still at the viewed patch", () => {
  const marked = new Map([
    [main.path, main.fingerprint],
    [test.path, "earlier"],
  ]);

  expect(
    matchingFiles(files, { ...emptyFilters, hideViewed: true }, marked),
  ).toEqual([test, docs]);
});
