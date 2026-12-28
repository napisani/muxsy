import type { Hunk, Line } from "./changeModel.ts";
import { lineNumber, type LinePoint } from "./diffAnchor.ts";

export type Span = { start: number; end: number };

export type Match = Span & { line: Line; at: number };

// The preview ends after twelve context lines. Only a complete read can
// distinguish that boundary from the end of the file.
const previewContext = 12;

export function contextGap(
  lines: readonly Line[],
  location: "leading" | "middle" | "trailing",
  complete: boolean,
  shown: ReadonlyMap<number, number>,
) {
  const down = lines[0]?.after;
  const up = lines.at(-1)?.after;

  if (down === undefined || up === undefined) {
    return undefined;
  }

  const earlier = location === "leading";
  const later = location === "trailing";

  const load =
    !complete &&
    ((earlier && down > 1) || (later && lines.length >= previewContext));

  // A full read can join two hunks. The unchanged lines next to the edits stay put.
  const head = earlier ? 0 : Math.min(lines.length, 3 + (shown.get(down) ?? 0));

  const tail = later
    ? 0
    : Math.min(lines.length - head, 3 + (shown.get(up) ?? 0));

  const hidden = lines.length - head - tail;

  if (!load && hidden <= 2) {
    return undefined;
  }

  return { head, tail, hidden, load, down, up };
}

export function hunkStops(hunks: readonly Hunk[]): LinePoint[] {
  return hunks.flatMap(({ lines }, hunk) => {
    const first = lines.find(
      (line) => line.kind === "added" || line.kind === "deleted",
    );

    if (!first) {
      return [];
    }

    const side = first.kind === "deleted" ? "before" : "after";
    const number = lineNumber(first, side);

    return number === undefined ? [] : [{ hunk, side, number }];
  });
}

export function findMatches(lines: readonly Line[], input: string) {
  const query = input.trim().slice(0, 256);

  const matches: Match[] = [];

  if (!query) {
    return { matches, truncated: false };
  }

  const escaped = query.replace(/[\\^$.*+?()[\]{}|]/g, "\\$&");

  const pattern = new RegExp(
    escaped,
    query === query.toLowerCase() ? "giu" : "gu",
  );

  for (const line of lines) {
    if (line.kind === "note") {
      continue;
    }

    for (const match of line.text.matchAll(pattern)) {
      if (matches.length >= 2000) {
        return { matches, truncated: true };
      }

      matches.push({
        line,
        start: match.index,
        end: match.index + match[0].length,
        at: matches.length,
      });
    }
  }

  return { matches, truncated: false };
}

const word = /[\p{L}\p{N}_$]+|\s+|[^\s]/gu;

export function wordEdits(before: string, after: string): [Span[], Span[]] {
  if (before.length > 2000 || after.length > 2000) {
    return [[], []];
  }

  const left = [...before.matchAll(word)];
  const right = [...after.matchAll(word)];
  const width = right.length + 1;

  if ((left.length + 1) * width > 16_384) {
    return [[], []];
  }

  const common = new Uint16Array((left.length + 1) * width);
  const lengthAt = (x: number, y: number) => common[x * width + y] ?? 0;

  for (let x = left.length - 1; x >= 0; x--) {
    for (let y = right.length - 1; y >= 0; y--) {
      common[x * width + y] =
        left[x]?.[0] === right[y]?.[0]
          ? 1 + lengthAt(x + 1, y + 1)
          : Math.max(lengthAt(x + 1, y), lengthAt(x, y + 1));
    }
  }

  const removed: Span[] = [];
  const added: Span[] = [];
  let x = 0;
  let y = 0;

  while (x < left.length || y < right.length) {
    const a = left[x];
    const b = right[y];

    if (a && b && a[0] === b[0]) {
      x++;
      y++;
    } else if (a && (!b || lengthAt(x + 1, y) >= lengthAt(x, y + 1))) {
      removed.push({ start: a.index, end: a.index + a[0].length });
      x++;
    } else if (b) {
      added.push({ start: b.index, end: b.index + b[0].length });
      y++;
    }
  }

  return lengthAt(0, 0) ? [removed, added] : [[], []];
}

export type PairedLine = { before?: Line; after?: Line; at: readonly number[] };

/** Rows of a split view: unchanged lines face themselves, each removed line faces the added line that replaced it. `at` holds their indexes. */
export function pairLines(lines: readonly Line[]): PairedLine[] {
  const rows: PairedLine[] = [];
  let at = 0;

  while (at < lines.length) {
    const line = lines[at];

    if (line?.kind === "same" || line?.kind === "note") {
      rows.push({ before: line, after: line, at: [at] });
      at++;
      continue;
    }

    const removed: number[] = [];
    const added: number[] = [];

    for (
      let kind = lines[at]?.kind;
      kind === "deleted" || kind === "added";
      kind = lines[at]?.kind
    ) {
      (kind === "deleted" ? removed : added).push(at);
      at++;
    }

    for (
      let index = 0;
      index < Math.max(removed.length, added.length);
      index++
    ) {
      const before = removed[index];
      const after = added[index];

      rows.push({
        before: before === undefined ? undefined : lines[before],
        after: after === undefined ? undefined : lines[after],
        at: [before, after].filter((entry) => entry !== undefined),
      });
    }
  }

  return rows;
}

/** The words that differ between each removed line and the added line facing it. */
export function editedWords(
  sections: readonly { lines: readonly Line[] }[],
): ReadonlyMap<Line, readonly Span[]> {
  const words = new Map<Line, readonly Span[]>();

  for (const { before, after } of sections.flatMap(({ lines }) =>
    pairLines(lines),
  )) {
    if (before?.kind === "deleted" && after?.kind === "added") {
      const [removed, added] = wordEdits(before.text, after.text);
      words.set(before, removed);
      words.set(after, added);
    }
  }

  return words;
}
