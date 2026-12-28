import type {
  DiffAnchor,
  DiffSide,
} from "../../components/Annotations/annotation.ts";
import type { Line } from "./changeModel.ts";

export type LinePoint = { hunk: number; side: DiffSide; number: number };

export type Checkout = Pick<
  DiffAnchor,
  "href" | "path" | "root" | "reviewKey" | "range" | "previousPath"
>;

export function lineNumber(line: Line, side: DiffSide): number | undefined {
  return side === "before" ? line.before : line.after;
}

export function anchorDiff(
  checkout: Checkout,
  lines: readonly Line[],
  first: LinePoint,
  last: LinePoint,
): DiffAnchor | undefined {
  if (first.side !== last.side || first.hunk !== last.hunk) {
    return undefined;
  }

  const start = Math.min(first.number, last.number);
  const end = Math.max(first.number, last.number);
  const excerpt = [];

  for (const line of lines) {
    const number = lineNumber(line, first.side);

    if (number !== undefined && number >= start && number <= end) {
      excerpt.push(line.text);
    }
  }

  if (excerpt.length !== end - start + 1) {
    return undefined;
  }

  return {
    kind: "diff",
    ...checkout,
    side: first.side,
    start,
    end,
    excerpt: excerpt.join("\n"),
  };
}

export function includesLine(
  anchor: Pick<DiffAnchor, "side" | "start" | "end"> | undefined,
  side: DiffSide,
  number: number,
): boolean {
  return (
    anchor?.side === side && number >= anchor.start && number <= anchor.end
  );
}
