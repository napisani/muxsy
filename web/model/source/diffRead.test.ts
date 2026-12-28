import { describe, expect, it } from "bun:test";
import { describeFile } from "./changeModel.ts";
import {
  contextGap,
  editedWords,
  findMatches,
  hunkStops,
  pairLines,
  wordEdits,
} from "./diffRead.ts";

const file = {
  path: "new.ts",
  previous_path: "old.ts",
  status: "modified" as const,
};

const index = "index ffffffffff..aaaaaaaaaa 100644\n";

const diff = describeFile({
  ...file,
  patch: `${index}@@ -2 +2 @@\n-const value = 'old';\n+const value = 'new';\n`,
});

const context = describeFile({
  ...file,
  patch: `${index}@@ -1,3 +1,3 @@\n // beginning\n-const value = 'old';\n+const value = 'new';\n // end\n`,
});

describe("reading a comparison", () => {
  it("stops at each hunk's first change", () => {
    expect(hunkStops(diff.hunks)).toEqual([
      { hunk: 0, side: "before", number: 2 },
    ]);
  });

  it("faces each removed line with the added line that replaced it", () => {
    const [hunk] = describeFile({
      ...file,
      patch: `${index}@@ -1,3 +1,2 @@\n same\n-old one\n-old two\n+new one\n`,
    }).hunks;

    const lines = hunk?.lines ?? [];

    expect(pairLines(lines).map(({ at }) => at)).toEqual([[0], [1, 3], [2]]);
    expect([...editedWords([{ lines }]).keys()]).toEqual(
      [lines[1], lines[3]].filter((line) => line !== undefined),
    );
  });

  it("keeps both expansion directions anchored when a complete patch joins hunks", () => {
    const lines = Array.from({ length: 125 }, (_, i) => ({
      kind: "same" as const,
      after: i + 4,
      before: i + 2,
      text: "",
    }));

    const shown = new Map<number, number>();
    const next = contextGap(lines.slice(0, 12), "trailing", false, shown);
    const previous = contextGap(lines.slice(-12), "leading", false, shown);

    if (!next?.load || !previous?.load) {
      throw new Error("expected both edges to offer more context");
    }

    shown.set(next.down, 50);
    expect(contextGap(lines, "middle", true, shown)).toMatchObject({
      head: 53,
      tail: 3,
      hidden: 69,
      load: false,
    });
    shown.set(previous.up, 50);
    expect(contextGap(lines, "middle", true, shown)).toMatchObject({
      head: 53,
      tail: 53,
      hidden: 19,
    });
    expect(
      contextGap(lines.slice(0, 11), "trailing", false, new Map()),
    ).toMatchObject({ load: false, hidden: 8 });
    expect(
      contextGap(lines.slice(0, 3), "trailing", false, new Map()),
    ).toBeUndefined();
  });

  it("finds literal occurrences, including punctuation and case-sensitive input", () => {
    const lines = context.hunks.flatMap((hunk) => hunk.lines);
    expect(
      findMatches(lines, "';").matches.map(({ at, start, end }) => ({
        at,
        start,
        end,
      })),
    ).toEqual([
      { at: 0, start: 18, end: 20 },
      { at: 1, start: 18, end: 20 },
    ]);
    expect(findMatches(lines, "VALUE").matches).toEqual([]);
  });

  it("only flags a partial result when a further match exists", () => {
    const line = { kind: "same" as const, text: "x".repeat(2000) };
    expect(findMatches([line], "x").truncated).toBe(false);
    expect(findMatches([line, line], "x").truncated).toBe(true);
  });

  it("marks changed words without changing the surrounding syntax or text", () => {
    const left = "const count = oldValue + 1";
    const right = "const count = newValue + 2";
    const [removed, added] = wordEdits(left, right);
    expect(removed.map(({ start, end }) => left.slice(start, end))).toEqual([
      "oldValue",
      "1",
    ]);
    expect(added.map(({ start, end }) => right.slice(start, end))).toEqual([
      "newValue",
      "2",
    ]);
  });
});
