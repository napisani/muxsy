import type { FileChange, Hunk, Line } from "./changeModel.ts";
import { lineNumber, type LinePoint } from "./diffAnchor.ts";

export type Span = { start: number; end: number };

export type Match = Span & { line: Line; at: number };

function patchIdentity(file: FileChange): string {
  const headers = file.patch.match(/^(?:index |old mode |new mode |new file mode |deleted file mode |similarity index ).*$/gm);
  const changed = file.hunks.flatMap(({ lines }) => lines.filter(({ kind }) => kind !== "same").map(({ kind, before, after, text }) => [kind, before, after, text]));

  return JSON.stringify([file.path, file.previous_path, file.status, headers, changed]);
}

export function sameComparison(preview: FileChange, complete: FileChange): boolean {
  return !complete.deferred && !complete.problem && patchIdentity(preview) === patchIdentity(complete);
}

// The preview ends after twelve context lines. Only a complete read can
// distinguish that boundary from the end of the file.
const previewContext = 12;

export function contextGap(lines: readonly Line[], location: "leading" | "middle" | "trailing", complete: boolean, shown: ReadonlyMap<number, number>) {
  const down = lines[0]?.after;
  const up = lines.at(-1)?.after;

  if (down === undefined || up === undefined) {
    return undefined;
  }

  const earlier = location === "leading";
  const later = location === "trailing";
  const load = !complete && ((earlier && down > 1) || (later && lines.length >= previewContext));
  // A full read can join two hunks. The unchanged lines next to the edits stay put.
  const head = earlier ? 0 : 3 + (shown.get(down) ?? 0);
  const tail = later ? 0 : 3 + (shown.get(up) ?? 0);
  const hidden = lines.length - head - tail;

  if (!load && hidden <= 2) {
    return undefined;
  }

  return { head, tail, hidden, load, down, up };
}

export function hunkStops(hunks: readonly Hunk[]): LinePoint[] {
  return hunks.flatMap(({ lines }, hunk) => {
    const first = lines.find((line) => line.kind === "added" || line.kind === "deleted");

    if (!first) {
      return [];
    }

    const side = first.kind === "deleted" ? "before" : "after";
    const number = lineNumber(first, side);

    return number === undefined ? [] : [{ hunk, side, number }];
  });
}

export function findMatches(lines: readonly Line[], input: string): Match[] {
  const query = input.trim().slice(0, 256);

  if (!query) {
    return [];
  }

  const escaped = query.replace(/[\\^$.*+?()[\]{}|]/g, "\\$&");
  const pattern = new RegExp(escaped, query === query.toLowerCase() ? "giu" : "gu");
  const matches: Match[] = [];

  for (const line of lines) {
    if (line.kind === "note") {
      continue;
    }

    for (const match of line.text.matchAll(pattern)) {
      matches.push({ line, start: match.index, end: match.index + match[0].length, at: matches.length });

      if (matches.length >= 2000) {
        return matches;
      }
    }
  }

  return matches;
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
      common[x * width + y] = left[x]?.[0] === right[y]?.[0] ? 1 + lengthAt(x + 1, y + 1) : Math.max(lengthAt(x + 1, y), lengthAt(x, y + 1));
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
