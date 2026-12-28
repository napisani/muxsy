import { useCallback, useState, type ReactNode } from "react";
import { ResizeHandle } from "../ResizeHandle/ResizeHandle.tsx";
import { useResizable } from "../ResizeHandle/useResizable.ts";
import styles from "./Source.module.css";

export function FileSplit({
  active,
  wide,
  files,
  children,
  label,
  list,
  tree,
}: {
  list: { id: string; ref: React.RefObject<HTMLElement | null> };
  label: string;
  tree?: boolean;
  active: boolean;
  wide: boolean;
  files: ReactNode;
  children: ReactNode;
}) {
  const [saved, setSaved] = useState<number>();

  const limitsOf = useCallback(
    (container: number, rem: number) => {
      const max = Math.floor(container / 2);

      return {
        min: Math.min(Math.round(12 * rem), max),
        max,
        initial: Math.round((wide ? 17 : 15) * rem),
      };
    },
    [wide],
  );

  const { container, width, handle } = useResizable({
    active,
    limitsOf,
    saved,
    onSettle: setSaved,
  });

  return (
    <div
      ref={container}
      className={styles.fileSplit}
      style={{
        gridTemplateColumns: active
          ? `${width}px auto minmax(0, 1fr)`
          : undefined,
      }}
    >
      <aside
        {...list}
        className={styles.files}
        data-tree={tree}
        aria-label={label}
      >
        {files}
      </aside>
      {active ? (
        <ResizeHandle
          label={label}
          controls={list.id}
          width={width}
          handle={handle}
        />
      ) : null}
      {children}
    </div>
  );
}
