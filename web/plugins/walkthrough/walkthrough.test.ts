import { test } from "bun:test";
import { Schema } from "effect";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { drawingProblems } from "./drawing.ts";
import { example, instructions, lastCheck, writing } from "./request.ts";
import { locate, Walkthrough, type Note } from "./walkthrough.ts";

const hunk = (start: number, ...lines: string[]) => ({
  lines: lines.map((text, index) => ({ text, after: start + index })),
});

const note = (start: number, ...lines: string[]): Note => ({
  path: "a.ts",
  start,
  quote: lines.join("\n"),
  text: "Why",
});

test("the formats agents are told to copy can be read", async () => {
  const skill = await readFile(
    new URL("../../../skills/muxsy-walkthrough/SKILL.md", import.meta.url),
    "utf8",
  );

  const shown = /```json\n([^]*?)\n```/.exec(skill)?.[1] ?? "";
  const { data } = JSON.parse(shown);
  Schema.decodeUnknownSync(Walkthrough)(data);
  Schema.decodeUnknownSync(Walkthrough)(example);

  // Each has to work alone, so both hold the rules.
  for (const text of [skill, instructions]) {
    assert.ok(text.includes(writing));
    assert.ok(text.includes(lastCheck));
  }
});

test("a note stays on its lines, or follows them when they moved to one place", () => {
  assert.deepEqual(locate([hunk(10, "a", "b", "c")], note(11, "b", "c")), {
    hunk: 0,
    first: 1,
    last: 2,
    side: "after",
  });
  assert.deepEqual(
    locate([hunk(1, "x"), hunk(40, "new", "b", "c")], note(11, "b", "c")),
    { hunk: 1, first: 1, last: 2, side: "after" },
  );
});

test("a note is not placed on edited lines or guessed between two matches", () => {
  assert.equal(
    locate([hunk(10, "a", "b2", "c")], note(11, "b", "c")),
    undefined,
  );
  assert.equal(locate([hunk(20, "}", "a", "}")], note(11, "}")), undefined);
});

test("removed lines are found on the before side", () => {
  const lines = [
    { text: "old", before: 5 },
    { text: "new", after: 5 },
  ];

  assert.deepEqual(locate([{ lines }], { ...note(5, "old"), side: "before" }), {
    hunk: 0,
    first: 0,
    last: 0,
    side: "before",
  });
  assert.equal(locate([{ lines }], note(5, "old")), undefined);
});

test("a quote matches without the trailing space and newline an agent drops or adds", () => {
  assert.deepEqual(
    locate([hunk(1, "a  ", "b")], { start: 1, quote: "a\nb \n" }),
    { hunk: 0, first: 0, last: 1, side: "after" },
  );
});

test("a drawing far off the page is refused, since the page takes room for every cell", () => {
  const accepts = (column: number) =>
    Schema.is(Walkthrough)({
      ...example,
      overview: {
        kind: "flow",
        label: "F",
        nodes: [{ id: "a", label: "A", at: [column, 0] }],
        edges: [],
      },
    });

  assert.ok(accepts(11));
  assert.ok(!accepts(1e9));
});

test("a drawing that would leave out or misplace something says what is wrong", () => {
  const boxes = [
    { id: "a", label: "A", at: [0, 0], fields: [] },
    { id: "b", label: "B", at: [1, 0], fields: [] },
  ] as const;

  const entities = (
    links: { from: string; to: string }[],
    more: {
      id: string;
      label: string;
      at: [number, number];
      fields: [];
    }[] = [],
  ) =>
    drawingProblems(
      {
        kind: "entities",
        label: "E",
        boxes: [boxes[0], boxes[1], ...more],
        links,
      },
      1,
    );

  assert.deepEqual(entities([{ from: "a", to: "b" }]), []);
  assert.equal(entities([{ from: "a", to: "z" }]).length, 1);
  assert.deepEqual(
    entities([], [{ id: "a", label: "Again", at: [1, 0], fields: [] }]),
    ['ID "a" is used twice.', 'Cell "1,0" is used twice.'],
  );
  assert.equal(
    drawingProblems(
      {
        kind: "sequence",
        label: "S",
        lanes: [{ id: "a", label: "A" }],
        messages: [{ from: "a", to: "z", text: "call" }],
      },
      1,
    ).length,
    1,
  );
  assert.equal(
    drawingProblems(
      {
        kind: "flow",
        label: "F",
        nodes: [{ id: "a", label: "A", at: [0, 0], step: 2 }],
        edges: [],
      },
      1,
    ).length,
    1,
  );
  assert.equal(
    drawingProblems(
      { kind: "table", label: "T", head: ["One", "Two"], rows: [["1"]] },
      1,
    ).length,
    1,
  );
});
