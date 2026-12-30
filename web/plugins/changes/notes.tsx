import { noteLines, type DiffNote, type Hunk } from "@muxsy/sdk";

/** Puts each note on its lines. through counts the lines to draw to show them all. */
export function placeNotes(
  notes: readonly DiffNote[] = [],
  hunks: readonly Hunk[],
) {
  const found = notes.map(({ id, locate, card }) => {
    const place = locate(hunks);

    return {
      id,
      place,
      card: (
        <div key={id} data-note={id}>
          {card(!place)}
        </div>
      ),
    };
  });

  const placed = found.flatMap(({ place, card }) =>
    place ? [{ place, card }] : [],
  );

  return {
    lines: noteLines(hunks, placed),
    lost: found.filter(({ place }) => !place),
    through: Math.max(
      0,
      ...placed.map(({ place }) =>
        hunks
          .slice(0, place.hunk)
          .reduce((sum, { lines }) => sum + lines.length, place.last + 1),
      ),
    ),
  };
}

/** The card of a note, once it is drawn. */
export function noteElement(region: HTMLElement | null, id: string) {
  return region?.querySelector<HTMLElement>(`[data-note="${CSS.escape(id)}"]`);
}
