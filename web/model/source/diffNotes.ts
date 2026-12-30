import type { ReactNode } from "react";
import type { Line } from "./changeModel.ts";

/** Line indexes within one hunk, on one side of it. They span any lines of the other side in between. */
export type DiffPlace = {
  hunk: number;
  first: number;
  last: number;
  side: "before" | "after";
};

type Noted = { sides: Set<DiffPlace["side"]>; cards: ReactNode[] };

/** What to mark on each noted line, and to draw under it. */
export type LineNotes = ReadonlyMap<Line, Noted>;

/** Marks the lines of each place, and draws its card under the last of them. */
export function noteLines(
  hunks: readonly { lines: readonly Line[] }[],
  places: readonly { place: DiffPlace; card?: ReactNode }[],
): LineNotes {
  const notes = new Map<Line, Noted>();

  for (const { place, card } of places) {
    const { hunk, first, last, side } = place;
    const lines = hunks[hunk]?.lines.slice(first, last + 1) ?? [];

    for (const line of lines) {
      const noted = notes.get(line) ?? { sides: new Set(), cards: [] };

      if (line[side] !== undefined) {
        noted.sides.add(side);
      }

      if (card && line === lines.at(-1)) {
        noted.cards.push(card);
      }

      notes.set(line, noted);
    }
  }

  return notes;
}
