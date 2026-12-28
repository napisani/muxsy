import { useRef } from "react";
import styles from "./ResizeHandle.module.css";
import type { useResizable } from "./useResizable.ts";

/** Drags, or moves with the arrow keys, the edge between a column and what is beside it. */
export function ResizeHandle({
  label,
  controls,
  width,
  handle: { limits, drag, settle },
}: {
  label: string;
  controls: string;
  width: number;
  handle: ReturnType<typeof useResizable>["handle"];
}) {
  const from = useRef<{ start: number; width: number } | undefined>(undefined);

  return (
    <div
      className={styles.handle}
      role="separator"
      tabIndex={0}
      aria-label={`${label} width`}
      aria-controls={controls}
      aria-orientation="vertical"
      aria-valuemin={limits.min}
      aria-valuemax={limits.max}
      aria-valuenow={width}
      aria-valuetext={`${width} pixels`}
      title="Drag or use ← and → to resize. Double-click to reset."
      onPointerDown={(event) => {
        if (event.button === 0 && event.isPrimary) {
          event.currentTarget.setPointerCapture(event.pointerId);
          from.current = { start: event.clientX, width };
        }
      }}
      onPointerMove={(event) => {
        if (
          event.isPrimary &&
          from.current &&
          event.currentTarget.hasPointerCapture(event.pointerId)
        ) {
          drag(from.current.width + event.clientX - from.current.start);
        }
      }}
      onLostPointerCapture={(event) => {
        if (event.isPrimary && from.current) {
          const moved = width !== from.current.width;
          from.current = undefined;

          if (moved) {
            settle(width);
          }
        }
      }}
      onDoubleClick={() => settle()}
      onKeyDown={(event) => {
        switch (event.key) {
          case "ArrowLeft":
            settle(width - 16);
            break;
          case "ArrowRight":
            settle(width + 16);
            break;
          case "Home":
            settle(limits.min);
            break;
          case "End":
            settle(limits.max);
            break;
          case "Enter":
            settle();
            break;
          default:
            return;
        }

        event.preventDefault();
      }}
    />
  );
}
