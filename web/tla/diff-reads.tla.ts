import {
  contextGap,
  findMatches,
  wordEdits,
} from "../model/source/diffRead.ts";
import type { Line } from "../model/source/changeModel.ts";

type Edge = "leading" | "middle" | "trailing";

let size: 2 | 12 | 18 = 12;
let edge: Edge = "middle";
let extra: 0 | 3 | 20 = 0;
let complete = false;
let swapped = false;

export function inspect(
  lines: 2 | 12 | 18,
  where: Edge,
  expansion: 0 | 3 | 20,
  final: boolean,
  reversed: boolean,
) {
  size = lines;
  edge = where;
  extra = expansion;
  complete = final;
  swapped = reversed;
}

export function contextDoesNotCountTheSameLineTwice(): boolean {
  const lines: Line[] = Array.from({ length: size }, (_, i) => ({
    kind: "same",
    text: "a",
    after: i + 4,
  }));

  const gap = contextGap(
    lines,
    edge,
    complete,
    new Map([
      [4, extra],
      [size + 3, extra],
    ]),
  );

  return (
    !gap ||
    (gap.head >= 0 &&
      gap.tail >= 0 &&
      gap.hidden >= 0 &&
      gap.head + gap.tail + gap.hidden === size)
  );
}

export function wordChangesLeaveTheSameUnmarkedText(): boolean {
  const old = swapped ? "shared bar!" : "shared foo.";
  const next = swapped ? "shared foo." : "shared bar!";
  const [removed, added] = wordEdits(old, next);

  return (
    removed.map((span) => old.slice(span.start, span.end)).join("") ===
      old.slice(7) &&
    added.map((span) => next.slice(span.start, span.end)).join("") ===
      next.slice(7)
  );
}

export function searchSpansPointToLiteralMatchesOnCodeLines(): boolean {
  const lines: Line[] = [
    { kind: "same", text: "x. y. Z" },
    {
      kind: "note",
      text: "ignore.",
    },
  ];

  const { matches } = findMatches(lines, swapped ? "y" : ".");

  return (
    matches.map((item) => item.start).join() === (swapped ? "3" : "1,4") &&
    matches.every(
      ({ start, end, line }) => end === start + 1 && line.kind === "same",
    )
  );
}
