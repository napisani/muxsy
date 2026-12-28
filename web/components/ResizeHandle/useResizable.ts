import { useLayoutEffect, useRef, useState } from "react";

export type Limits = { min: number; max: number; initial: number };

/** The width of a column beside a resize handle, kept within limits taken from the container's width in pixels. */
export function useResizable({
  active,
  limitsOf,
  saved,
  onSettle,
}: {
  active: boolean;
  limitsOf: (container: number, rem: number) => Limits;
  /** The width chosen earlier, or undefined for the initial one. */
  saved?: number;
  /** Called once a drag or key press settles, with undefined to go back to the initial width. */
  onSettle: (width: number | undefined) => void;
}) {
  const container = useRef<HTMLDivElement>(null);
  const [dragged, setDragged] = useState<number>();

  const [limits, setLimits] = useState<Limits>(() =>
    limitsOf(window.innerWidth, 16),
  );

  useLayoutEffect(() => {
    const node = container.current;

    if (!node || !active) {
      return;
    }

    const measure = (width: number) =>
      setLimits(
        limitsOf(
          width,
          parseFloat(getComputedStyle(document.documentElement).fontSize),
        ),
      );

    const observer = new ResizeObserver(([entry]) => {
      if (entry) {
        measure(entry.contentRect.width);
      }
    });

    measure(node.clientWidth);
    observer.observe(node);

    return () => observer.disconnect();
  }, [active, limitsOf]);

  const clamp = (value: number) =>
    Math.max(limits.min, Math.min(limits.max, Math.round(value)));

  return {
    container,
    width: clamp(dragged ?? saved ?? limits.initial),
    handle: {
      limits,
      drag: (width: number) => setDragged(clamp(width)),
      settle(width?: number) {
        setDragged(undefined);
        onSettle(width === undefined ? undefined : clamp(width));
      },
    },
  };
}
