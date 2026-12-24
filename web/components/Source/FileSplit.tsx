import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import styles from "./Source.module.css";

export function FileSplit({ active, wide, files, children, label, list, tree }: {
  list: { id: string; ref: React.RefObject<HTMLElement | null> };
  label: string;
  tree?: boolean;
  active: boolean;
  wide: boolean;
  files: ReactNode;
  children: ReactNode;
}) {
  const container = useRef<HTMLDivElement>(null);
  const drag = useRef<{ start: number; width: number } | undefined>(undefined);
  const [preferred, setPreferred] = useState<number>();
  const [limits, setLimits] = useState({ min: 192, max: 400, initial: 240 });

  useLayoutEffect(() => {
    const node = container.current;

    if (!node || !active) {
      return;
    }

    function measure(width: number) {
      const rem = parseFloat(getComputedStyle(document.documentElement).fontSize);
      const max = Math.floor(width / 2);
      setLimits({ min: Math.min(Math.round(12 * rem), max), max, initial: Math.round((wide ? 17 : 15) * rem) });
    }

    const observer = new ResizeObserver(([entry]) => {
      if (entry) {
        measure(entry.contentRect.width);
      }
    });

    measure(node.clientWidth);
    observer.observe(node);

    return () => observer.disconnect();
  }, [active, wide]);

  const clamp = (value: number) => Math.max(limits.min, Math.min(limits.max, Math.round(value)));
  const width = clamp(preferred ?? limits.initial);
  const columns = active ? `${width}px auto minmax(0, 1fr)` : undefined;

  return <div ref={container} className={styles.fileSplit} style={{ gridTemplateColumns: columns }}>
    <aside {...list} className={styles.files} data-tree={tree} aria-label={label}>{files}</aside>
    {active ? <div className={styles.divider} role="separator" tabIndex={0}
      aria-label={`${label} width`} aria-controls={list.id} aria-orientation="vertical"
      aria-valuemin={limits.min} aria-valuemax={limits.max} aria-valuenow={width} aria-valuetext={`${width} pixels`}
      title="Drag or use ← and → to resize. Double-click to reset."
      onPointerDown={(event) => {
        if (event.button === 0 && event.isPrimary) {
          event.currentTarget.setPointerCapture(event.pointerId);
          drag.current = { start: event.clientX, width };
        }
      }}
      onPointerMove={(event) => {
        if (event.isPrimary && drag.current && event.currentTarget.hasPointerCapture(event.pointerId)) {
          setPreferred(clamp(drag.current.width + event.clientX - drag.current.start));
        }
      }}
      onLostPointerCapture={(event) => {
        if (event.isPrimary) {
          drag.current = undefined;
        }
      }}
      onDoubleClick={() => setPreferred(undefined)}
      onKeyDown={(event) => {
        switch (event.key) {
          case "ArrowLeft": setPreferred(clamp(width - 16)); break;
          case "ArrowRight": setPreferred(clamp(width + 16)); break;
          case "Home": setPreferred(limits.min); break;
          case "End": setPreferred(limits.max); break;
          case "Enter": setPreferred(undefined); break;
          default: return;
        }

        event.preventDefault();
      }}
    /> : null}
    {children}
  </div>;
}
