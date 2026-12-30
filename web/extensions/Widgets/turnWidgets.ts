import type { Turn, Widget } from "../../api/contracts.ts";

/**
 * The widgets opened during a turn: from when it began until the next one
 * did. A widget opened before the first turn shown belongs to none of them.
 */
export function widgetsOfTurn(
  widgets: readonly Widget[],
  turn: Turn,
  next: Turn | undefined,
  openings: ReadonlyMap<string, string>,
): readonly Widget[] {
  const from = Date.parse(turn.began ?? "");
  const until = next ? Date.parse(next.began ?? "") : Number.POSITIVE_INFINITY;

  return widgets.filter((widget) => {
    // The record and the daemon clock need not agree.
    const recorded = openings.get(widget.id);

    if (recorded !== undefined) {
      return recorded === turn.id;
    }

    const opened = Date.parse(widget.opened ?? "");

    return opened >= from && opened < until;
  });
}
