import type { MouseEvent, PointerEvent } from "react";
import type { LinePoint } from "../../model/source/diffAnchor.ts";
import styles from "./Source.module.css";
import type { useLineSelection } from "./useCodeLines.tsx";

function pointOf(gutter?: HTMLElement | null): LinePoint | undefined {
  const side = gutter?.dataset.side;

  if (gutter && (side === "before" || side === "after")) {
    return {
      hunk: Number(gutter.dataset.hunk),
      side,
      number: Number(gutter.dataset.line),
    };
  }
}

function dragGutter(event: PointerEvent) {
  return event.target instanceof Element
    ? event.target.closest<HTMLButtonElement>("button[data-hunk]:enabled")
    : null;
}

/** Delegate across the default rows so large files don't need pointer handlers per line. */
export function rowEvents(
  events: ReturnType<typeof useLineSelection>["events"],
) {
  return {
    ...events,
    onPointerDown(event: PointerEvent) {
      events.onPointerDown(event, pointOf(dragGutter(event)));
    },
    onPointerMove(event: PointerEvent) {
      events.onPointerMove(
        event,
        event.buttons === 1 ? pointOf(dragGutter(event)) : undefined,
      );
    },
    onPointerUp(event: PointerEvent) {
      const gutter = dragGutter(event);
      events.onPointerUp(event, pointOf(gutter), gutter);
    },
    onClick(event: MouseEvent) {
      const { target } = event;

      if (!(target instanceof Element) || target.closest("button")) {
        return;
      }

      const row = target.closest(`.${styles.line}`);

      // Unified context exists on both sides; the enabled gutter limits range selection.
      const gutter =
        row?.querySelector<HTMLElement>(
          '[data-side="after"][data-line]:not(:disabled)',
        ) ??
        row?.querySelector<HTMLElement>(
          '[data-side="before"][data-line]:not(:disabled)',
        );

      events.onClick(event, pointOf(gutter), gutter);
    },
  };
}
