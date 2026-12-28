import type { Widget } from "../../api/contracts.ts";

/** The widget opened or revised last. */
export function newestWidget(items: readonly Widget[]): Widget | undefined {
  return items.reduce<Widget | undefined>(
    (newest, item) =>
      newest &&
      Date.parse(newest.updated ?? "") > Date.parse(item.updated ?? "")
        ? newest
        : item,
    undefined,
  );
}
