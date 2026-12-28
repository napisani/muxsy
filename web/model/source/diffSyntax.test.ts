import { Effect } from "effect";
import { expect, it } from "bun:test";
import { describeFile } from "./changeModel.ts";
import { highlightPatch } from "./diffSyntax.ts";

it("colors unchanged context using each side's own syntax without changing the source", async () => {
  const file = describeFile({
    path: "src/source.ts",
    status: "modified",
    patch: [
      "@@ -1,3 +1,3 @@",
      "-/*",
      "+const before = true;",
      " const value = '<tag>';",
      "-*/",
      "+const after = true;",
    ].join("\n"),
  });

  const context = file.hunks[0]?.lines.find((line) => line.kind === "same");

  if (!context) {
    throw new Error("Expected one context line");
  }

  const syntax = await Effect.runPromise(highlightPatch(file.path, file.hunks));
  const before = syntax?.before.get(context);
  const after = syntax?.after.get(context);
  expect(before?.map((token) => token.content).join("")).toBe(context.text);
  expect(after?.map((token) => token.content).join("")).toBe(context.text);
  expect(new Set(before?.map((token) => token.color)).size).toBe(1);
  expect(new Set(after?.map((token) => token.color)).size).toBeGreaterThan(1);
});

it("leaves unsupported and oversized diffs as plain text", async () => {
  const line = { kind: "added", after: 1, text: "const number = 42;" } as const;
  expect(
    await Effect.runPromise(highlightPatch("example.txt", [{ lines: [line] }])),
  ).toBeUndefined();
  expect(
    await Effect.runPromise(
      highlightPatch("example.ts", [
        { lines: [{ ...line, text: "x".repeat(200_001) }] },
      ]),
    ),
  ).toBeUndefined();
});
