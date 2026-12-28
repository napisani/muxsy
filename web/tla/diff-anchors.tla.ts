import {
  anchorDiff,
  type Checkout,
  includesLine,
} from "../model/source/diffAnchor.ts";
import type { Line } from "../model/source/changeModel.ts";

type Position = 1 | 2 | 3;

type Side = "before" | "after";

const checkout: Checkout = {
  href: "#a",
  path: "a.ts",
  root: "/sample",
  reviewKey: "example",
  range: { before: "base" },
};

const lines: Line[] = [
  { kind: "same", text: "first", before: 1, after: 1 },
  { kind: "deleted", text: "old", before: 2 },
  { kind: "added", text: "new", after: 2 },
];

let start: Position = 1;
let end: Position = 2;
let firstSide: Side = "after";
let lastSide: Side = "after";
let sameHunk = true;

export function select(
  a: Position,
  b: Position,
  from: Side,
  to: Side,
  oneHunk: boolean,
) {
  start = a;
  end = b;
  firstSide = from;
  lastSide = to;
  sameHunk = oneHunk;
}

function anchor() {
  return anchorDiff(
    checkout,
    lines,
    {
      number: start,
      hunk: 0,
      side: firstSide,
    },
    { number: end, hunk: sameHunk ? 0 : 1, side: lastSide },
  );
}

export function onlyOneHunkAndOneSideCanBeAnchored(): boolean {
  return (
    Boolean(anchor()) ===
    (sameHunk && firstSide === lastSide && start !== 3 && end !== 3)
  );
}

export function excerptUsesOnlyTheChosenSideInFileOrder(): boolean {
  const result = anchor();

  if (!result) {
    return true;
  }

  const changed = firstSide === "before" ? "old" : "new";
  const sameLine = start === 1 ? "first" : changed;
  const expected = start === end ? sameLine : `first\n${changed}`;

  return (
    result.excerpt === expected &&
    includesLine(result, firstSide, start) &&
    includesLine(result, lastSide, end) &&
    !includesLine(result, firstSide, 3)
  );
}
